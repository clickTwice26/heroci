package worker

import (
	"context"
	"fmt"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/deploy"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/expr"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

// deployAll runs the deploys of hero.yml after the jobs, one environment
// at a time in name order. It returns a failed outcome for the first deploy
// that did not succeed, and stops there: a later environment (say
// production after staging) must not get what failed in an earlier one.
func (d Deps) deployAll(ctx context.Context, f *config.File, run store.Run, work string, jobs runner.Result, log *runner.Log, secrets map[string]string) (outcome, bool) {
	if d.Deployer == nil || len(f.Deploy) == 0 {
		return outcome{}, true
	}
	if d.Shadow != nil && d.Shadow(run.Repo) {
		log.Printf("hero", "not deploying: the repository is in shadow mode (shadow: true in server.yml)")
		return outcome{}, true
	}
	if run.Event == pipeline.EventPullRequest {
		// Security: a pull request is code nobody has merged yet.
		log.Printf("hero", "not deploying: pull request runs never deploy")
		return outcome{}, true
	}
	info := runInfo(run)
	vars := map[string]string{"event": run.Event, "branch": info.Branch, "tag": info.Tag, "sha": run.SHA}
	for _, env := range config.DeployNames(f) {
		settings := f.Deploy[env]
		if ok, why := shouldDeploy(settings, jobs, vars); !ok {
			log.Printf("deploy:"+env, "not deploying: %s", why)
			continue
		}
		if missing := missingSecrets(settings.Secrets, secrets); len(missing) > 0 {
			err := errcode.New(errcode.SecretMissing, "secrets not set: %s", strings.Join(missing, ", "))
			log.Printf("deploy:"+env, "not deploying: %v", err)
			return outcome{state.Failed, fmt.Sprintf("deploy to %s: %v", env, err)}, false
		}
		if settings.Approval == "required" {
			if stop := d.waitForApproval(ctx, run, env, settings, log); stop != nil {
				return *stop, false
			}
		}
		result, err := d.Deployer.Deploy(ctx, deploy.Request{
			RunID: run.ID, Repo: run.Repo, Env: env, SHA: run.SHA, Source: work,
			Config: settings, Auto: run.Event == pipeline.EventPush, Secrets: secrets,
		}, log)
		switch {
		case err != nil:
			return failure(ctx, fmt.Errorf("deploy to %s: %w", env, err)), false
		case !result.OK():
			return outcome{state.Failed, fmt.Sprintf("deploy to %s %s: %s", env, result.State, result.Reason)}, false
		}
	}
	return outcome{}, true
}

func missingSecrets(names []string, values map[string]string) []string {
	var missing []string
	for _, name := range names {
		if _, ok := values[name]; !ok {
			missing = append(missing, name)
		}
	}
	return missing
}

// shouldDeploy decides whether an environment is deployed after the jobs.
func shouldDeploy(settings *config.Deploy, jobs runner.Result, vars map[string]string) (bool, string) {
	if len(settings.Needs) == 0 && !jobs.OK() {
		return false, "not every job succeeded"
	}
	for _, need := range settings.Needs {
		if !jobSucceeded(jobs, need) {
			return false, fmt.Sprintf("job %q did not succeed", need)
		}
	}
	if settings.When == "" {
		return true, ""
	}
	e, err := expr.Compile(settings.When)
	if err != nil {
		return false, err.Error()
	}
	ok, err := e.Eval(expr.Env{Vars: vars})
	if err != nil {
		return false, err.Error()
	}
	if !ok {
		return false, fmt.Sprintf("`when: %s` is false", settings.When)
	}
	return true, ""
}

// jobSucceeded reports whether every instance of a job (one per matrix
// combination, with IDs like "test[go=1.26]") succeeded.
func jobSucceeded(jobs runner.Result, name string) bool {
	found := false
	for _, j := range jobs.Jobs {
		if j.ID != name && !strings.HasPrefix(j.ID, name+"[") {
			continue
		}
		found = true
		if j.Status != runner.Success && (j.Status != runner.Failed || !j.Allowed) {
			return false
		}
	}
	return found
}
