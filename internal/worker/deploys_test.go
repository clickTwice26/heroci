//go:build unix

package worker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/deploy"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

// withDeploy is a pipeline that builds "app" and deploys it to srv.
func withDeploy(srv, when, health string) string {
	return fmt.Sprintf(`version: 1
on: { push: {} }
jobs:
  build:
    steps:
      - run: mkdir -p dist && echo "built $HERO_SHORT_SHA" > dist/app
deploy:
  production:
    needs: [build]
    when: %q
    provider: release
    files: [dist/app]
    to: %s
    health: { command: %q, stable_for: 50ms, interval: 10ms, timeout: 2s }
`, when, srv, health)
}

func TestRunDeploysAfterTheJobs(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.deps.Deployer = &deploy.Engine{DB: e.deps.DB, Env: SafeEnv()}
	srv := filepath.Join(t.TempDir(), "srv")

	sha := e.commit(withDeploy(srv, "branch == 'main'", "test -f dist/app"))
	if got := e.deps.execute(ctx, e.queue("acme/app", sha)); got.state != state.Success {
		t.Fatalf("outcome = %+v", got)
	}
	live, err := os.ReadFile(filepath.Join(srv, "current", "dist", "app"))
	if err != nil || strings.TrimSpace(string(live)) != "built "+sha[:7] {
		t.Errorf("live app = %q, %v", live, err)
	}
	deploys, _ := e.deps.DB.ListDeploys(ctx, store.DeployFilter{})
	if len(deploys) != 1 || deploys[0].State != store.DeploySuccess || deploys[0].Env != "production" {
		t.Errorf("deploys = %+v", deploys)
	}

	// A failing health check fails the run, and the old release stays live.
	bad := e.commit(withDeploy(srv, "branch == 'main'", "false"))
	got := e.deps.execute(ctx, e.queue("acme/app", bad))
	if got.state != state.Failed || !strings.Contains(got.reason, "deploy to production rolled_back") {
		t.Errorf("outcome = %+v", got)
	}
	if again, _ := os.ReadFile(filepath.Join(srv, "current", "dist", "app")); string(again) != string(live) {
		t.Errorf("live app changed to %q", again)
	}

	// `when` false: no deploy, the run still succeeds.
	other := e.commit(withDeploy(srv, "branch == 'release'", "true"))
	if got := e.deps.execute(ctx, e.queue("acme/app", other)); got.state != state.Success {
		t.Errorf("outcome = %+v", got)
	}
	if deploys, _ := e.deps.DB.ListDeploys(ctx, store.DeployFilter{}); len(deploys) != 2 {
		t.Errorf("a deploy ran although `when` was false: %+v", deploys)
	}
}

func TestShouldDeploy(t *testing.T) {
	jobs := runner.Result{Jobs: []runner.JobResult{
		{ID: "test[go=1.26]", Status: runner.Success},
		{ID: "test[go=1.27]", Status: runner.Failed, Allowed: true},
		{ID: "build", Status: runner.Success},
		{ID: "lint", Status: runner.Failed},
	}}
	vars := map[string]string{"branch": "main"}
	tests := []struct {
		name     string
		settings config.Deploy
		want     bool
		why      string
	}{
		{"needs met", config.Deploy{Needs: []string{"test", "build"}}, true, ""},
		{"need failed", config.Deploy{Needs: []string{"lint"}}, false, `job "lint" did not succeed`},
		{"no needs: all jobs must pass", config.Deploy{}, false, "not every job succeeded"},
		{"when true", config.Deploy{Needs: []string{"build"}, When: "branch == 'main'"}, true, ""},
		{"when false", config.Deploy{Needs: []string{"build"}, When: "branch == 'x'"}, false, "is false"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ok, why := shouldDeploy(&tt.settings, jobs, vars)
			if ok != tt.want || !strings.Contains(why, tt.why) {
				t.Errorf("shouldDeploy = %v, %q", ok, why)
			}
		})
	}
}

func TestPullRequestsNeverDeploy(t *testing.T) {
	var buf strings.Builder
	d := Deps{Deployer: &deploy.Engine{}} // no database: touching it would panic
	f := &config.File{Deploy: map[string]*config.Deploy{"production": {}}}
	run := store.Run{Event: "pull_request", Ref: "main"}
	if _, ok := d.deployAll(context.Background(), f, run, "", runner.Result{}, runner.NewLog(&buf), nil); !ok {
		t.Error("a pull request run failed because of its deploy section")
	}
	if !strings.Contains(buf.String(), "never deploy") {
		t.Errorf("log: %q", buf.String())
	}
}

func TestShadowRepositoriesNeverDeploy(t *testing.T) {
	var buf strings.Builder
	d := Deps{Deployer: &deploy.Engine{}, Shadow: func(repo string) bool { return repo == "acme/app" }} // no database: touching it would panic
	f := &config.File{Deploy: map[string]*config.Deploy{"production": {}}}
	run := store.Run{Repo: "acme/app", Event: "push", Ref: "main"}
	if _, ok := d.deployAll(context.Background(), f, run, "", runner.Result{}, runner.NewLog(&buf), nil); !ok {
		t.Error("a shadow run failed because of its deploy section")
	}
	if !strings.Contains(buf.String(), "shadow mode") {
		t.Errorf("log: %q", buf.String())
	}
}
