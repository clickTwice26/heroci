package runner

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/expr"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/workspace"
)

// Options configure a run.
type Options struct {
	Dir      string         // workspace: the checkout the pipeline runs in
	Env      []string       // base environment, usually os.Environ()
	Info     workspace.Info // commit being built
	Event    string         // what started the run: "manual", "push", ...
	Parallel int            // most jobs running at once; 0 means one per CPU
	Log      *Log
	Grace    time.Duration // see Command.Grace
}

// runJob runs the steps of one job in order and returns its status.
func runJob(ctx context.Context, job *pipeline.Job, opts Options) (Status, error) {
	jobCtx, cancel := context.WithTimeout(ctx, job.Timeout)
	defer cancel()

	var firstErr error
	for i := range job.Steps {
		step := &job.Steps[i]
		run, err := shouldRun(step.If, firstErr != nil, exprVars(job, opts))
		if err != nil {
			return Failed, err
		}
		if !run {
			opts.Log.Printf(job.ID, "- skipped: %s", step.Name)
			continue
		}

		err = runStep(jobCtx, job, step, opts)
		switch {
		case ctx.Err() != nil:
			return Cancelled, ctx.Err()
		case errors.Is(jobCtx.Err(), context.DeadlineExceeded):
			return Failed, errcode.New(errcode.StepTimeout, "job timed out after %s", job.Timeout)
		case err != nil && !step.AllowFailure && firstErr == nil:
			firstErr = err
		}
	}
	if firstErr != nil {
		return Failed, firstErr
	}
	return Success, nil
}

func runStep(ctx context.Context, job *pipeline.Job, step *pipeline.Step, opts Options) error {
	opts.Log.Printf(job.ID, "▶ %s", step.Name)
	start := time.Now()

	out := opts.Log.Writer(job.ID)
	err := Exec(ctx, Command{
		Script:  step.Run,
		Dir:     filepath.Join(opts.Dir, job.WorkingDir, step.WorkingDir),
		Env:     stepEnv(job, step, opts),
		Timeout: step.Timeout,
		Grace:   opts.Grace,
		Output:  out,
	})
	out.Flush()

	took := time.Since(start).Round(time.Millisecond)
	switch {
	case err == nil:
		opts.Log.Printf(job.ID, "✓ %s (%s)", step.Name, took)
	case step.AllowFailure:
		opts.Log.Printf(job.ID, "! %s failed, allowed: %v (%s)", step.Name, err, took)
	default:
		opts.Log.Printf(job.ID, "✗ %s: %v (%s)", step.Name, err, took)
	}
	return err
}

// shouldRun evaluates an `if:` condition. Without one, a step or job runs
// only when nothing before it failed, like `if: success()`.
func shouldRun(condition string, somethingFailed bool, vars map[string]string) (bool, error) {
	if condition == "" {
		return !somethingFailed, nil
	}
	e, err := expr.Compile(condition)
	if err != nil {
		return false, err
	}
	return e.Eval(expr.Env{
		Vars: vars,
		Funcs: map[string]func() bool{
			"success": func() bool { return !somethingFailed },
			"failure": func() bool { return somethingFailed },
			"always":  func() bool { return true },
		},
	})
}

// exprVars are the names `if:` expressions can use.
func exprVars(job *pipeline.Job, opts Options) map[string]string {
	vars := map[string]string{
		"event":  opts.Event,
		"branch": opts.Info.Branch,
		"sha":    opts.Info.SHA,
		"job":    job.Name,
	}
	for key, value := range job.Matrix {
		vars["matrix."+key] = value
	}
	return vars
}

// stepEnv builds a step's environment. Later layers win:
// base environment, HERO_* variables, job env (with matrix), step env.
func stepEnv(job *pipeline.Job, step *pipeline.Step, opts Options) []string {
	env := map[string]string{}
	for _, kv := range opts.Env {
		if key, value, ok := strings.Cut(kv, "="); ok {
			env[key] = value
		}
	}
	maps.Copy(env, map[string]string{
		"CI":             "true",
		"HERO":           "true",
		"HERO_EVENT":     opts.Event,
		"HERO_SHA":       opts.Info.SHA,
		"HERO_SHORT_SHA": opts.Info.ShortSHA,
		"HERO_BRANCH":    opts.Info.Branch,
		"HERO_JOB":       job.Name,
		"HERO_JOB_ID":    job.ID,
		"HERO_WORKSPACE": opts.Dir,
	})
	maps.Copy(env, job.Env)
	maps.Copy(env, step.Env)

	list := make([]string, 0, len(env))
	for _, key := range slices.Sorted(maps.Keys(env)) {
		list = append(list, key+"="+env[key])
	}
	return list
}
