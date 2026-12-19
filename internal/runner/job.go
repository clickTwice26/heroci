package runner

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/container"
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
	// Secrets holds the values of secrets, by name. A job gets only those
	// its `secrets:` lists; a listed name missing here fails the job.
	Secrets map[string]string
	// SkipDir keeps the fingerprints of steps with `inputs:`, so unchanged
	// steps are skipped in later runs. Empty: steps are never skipped.
	SkipDir string
	// Inputs are the run's resolved inputs (pipeline.ResolveInputs).
	Inputs map[string]string
	// CacheDir keeps the jobs' `cache:` archives. Empty: no caching, as on
	// your computer, where the checkout is your own working copy.
	CacheDir string
	// CacheReadOnly restores caches and skips unchanged steps, but saves
	// neither caches nor step fingerprints. Pull request runs use it, so a
	// pull request cannot plant a cache or a skip that other branches use.
	CacheReadOnly bool
	// ArtifactDir keeps this run's artifacts (artifacts.RunDir). Empty:
	// artifacts are not kept, as on your computer, where the files stay
	// in your checkout anyway.
	ArtifactDir string
	// Engine runs `container:` and `services:`. Nil: docker or podman is
	// found when a job needs one (container.Detect).
	Engine *container.Engine

	// Labels are this machine's labels, matched against `runs_on:`. Nil:
	// runs_on is not checked, as on your computer.
	Labels []string
	// Remote runs a job whose runs_on this machine does not match on
	// another machine (a hero agent). It writes the job's log to
	// opts.Log and its artifact files into opts.Dir, and returns its
	// outputs. Nil: such a job fails.
	Remote func(ctx context.Context, job *pipeline.Job, opts Options) (Status, map[string]string, error)

	// ActionsDir keeps the actions steps use (uses:), fetched once per
	// commit and shared by the machine's jobs. Empty: such steps fail.
	ActionsDir string
	// IDToken gives a job with id_token: true what its steps need to ask
	// for OIDC ID tokens, and a release to call when the job ends. Nil:
	// this machine is not an issuer, and such jobs get nothing.
	IDToken func(job *pipeline.Job) (env map[string]string, release func())
	// JobEnv is added to the environment of every step of the job: what
	// IDToken gave it, on an agent too.
	JobEnv map[string]string
	// Repo ("owner/name") and RunID tell actions which run they are in
	// (GITHUB_REPOSITORY, GITHUB_RUN_ID). Empty on your computer.
	Repo  string
	RunID int64

	containers *jobContainers // set by runJob for its own steps
	outputs    *outputFile    // set by RunJob: $HERO_OUTPUT
	state      *jobState      // set by runJob: what steps leave for later ones
}

// RunJob runs one job here, whatever its runs_on says. A hero agent uses
// it for the jobs the server sends.
func RunJob(ctx context.Context, job *pipeline.Job, opts Options) (Status, map[string]string, error) {
	out, err := newOutputFile()
	if err != nil {
		opts.Log.Printf(job.ID, "✗ %v", err)
		return Failed, nil, err
	}
	opts.outputs = out
	status, err := runJob(ctx, job, opts)
	outputs, readErr := out.read()
	if readErr != nil {
		opts.Log.Printf(job.ID, "✗ outputs: %v", readErr)
		if status == Success {
			status, err = Failed, readErr
		}
	}
	return status, outputs, err
}

// HasLabels reports whether a machine with labels can run a job that
// needs wanted.
func HasLabels(labels, wanted []string) bool {
	for _, w := range wanted {
		if !slices.Contains(labels, w) {
			return false
		}
	}
	return true
}

// runJob runs the steps of one job in order and returns its status.
func runJob(ctx context.Context, job *pipeline.Job, opts Options) (Status, error) {
	jobCtx, cancel := context.WithTimeout(ctx, job.Timeout)
	defer cancel()
	if err := checkSecrets(job, opts.Secrets); err != nil {
		opts.Log.Printf(job.ID, "✗ %v", err)
		return Failed, err
	}

	containers, err := startContainers(jobCtx, job, opts)
	if err != nil {
		opts.Log.Printf(job.ID, "✗ %v", err)
		if ctx.Err() != nil {
			return Cancelled, ctx.Err()
		}
		return Failed, err
	}
	defer containers.remove(ctx, opts.Log, job.ID)
	opts.containers = containers
	opts.state = newJobState()

	caches := restoreCaches(job, opts)
	status, err := runSteps(ctx, jobCtx, job, opts)
	// Actions' post steps run whatever happened, unless the run was
	// cancelled; with their own time, as the job's may be up.
	if status != Cancelled && len(opts.state.posts) > 0 {
		postCtx, cancelPosts := context.WithTimeout(ctx, pipeline.DefaultStepTimeout)
		defer cancelPosts()
		if perr := runPosts(postCtx, job, opts, status != Success); perr != nil && status == Success {
			status, err = Failed, perr
		}
	}
	if status == Success && !opts.CacheReadOnly {
		saveCaches(job, caches, opts)
	}
	return status, err
}

// runSteps runs the steps of one job in order and returns its status.
func runSteps(ctx, jobCtx context.Context, job *pipeline.Job, opts Options) (Status, error) {
	var firstErr error
	for i := range job.Steps {
		step := &job.Steps[i]
		before := outcome{success: firstErr == nil, failure: firstErr != nil}
		run, err := shouldRun(step.If, before, job, opts)
		if err != nil {
			opts.Log.Printf(job.ID, "✗ %s: %v", step.Name, err)
			return Failed, err
		}
		if !run {
			opts.Log.Printf(job.ID, "- skipped: %s", step.Name)
			continue
		}

		err = runOrSkip(jobCtx, job, i, opts)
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

// runOrSkip runs step i of job, unless its inputs are unchanged since
// its last success.
func runOrSkip(ctx context.Context, job *pipeline.Job, i int, opts Options) error {
	step := &job.Steps[i]
	skip := newSkipper(opts.SkipDir)
	if skip == nil || len(step.Inputs) == 0 {
		return runStep(ctx, job, step, opts)
	}
	fp, err := skip.fingerprint(job, step, opts.Dir)
	if err != nil {
		opts.Log.Printf(job.ID, "! %s: cannot check inputs, running it: %v", step.Name, err)
		return runStep(ctx, job, step, opts)
	}
	if skip.unchanged(job, i, fp) {
		opts.Log.Printf(job.ID, "✓ %s (inputs unchanged, skipped)", step.Name)
		return nil
	}

	err = runStep(ctx, job, step, opts)
	if err != nil {
		skip.forget(job, i)
		return err
	}
	if opts.CacheReadOnly {
		return nil
	}
	if werr := skip.remember(job, i, fp); werr != nil {
		opts.Log.Printf(job.ID, "! %s: cannot record inputs: %v", step.Name, werr)
	}
	return nil
}

func runStep(ctx context.Context, job *pipeline.Job, step *pipeline.Step, opts Options) error {
	opts.Log.Printf(job.ID, "▶ %s", step.Name)
	start := time.Now()
	var err error
	if step.Uses != "" {
		err = runAction(ctx, job, step, opts)
	} else {
		offset := int64(-1)
		if step.ID != "" {
			offset = opts.outputs.size()
		}
		defer func() { recordStepOutputs(step, opts, offset) }()
		out := opts.Log.Writer(job.ID)
		dir := filepath.Join(opts.Dir, job.WorkingDir, step.WorkingDir)
		err = Exec(ctx, Command{
			Script:  step.Run,
			Args:    opts.containers.execArgs(job, step, opts, dir),
			Dir:     dir,
			Env:     opts.containers.execEnv(stepEnv(job, step, opts)),
			Timeout: step.Timeout,
			Grace:   opts.Grace,
			Output:  out,
		})
		out.Flush()
	}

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

// recordStepOutputs makes what a run: step with an id wrote to
// $HERO_OUTPUT its steps.<id>.outputs too, as $GITHUB_OUTPUT is a step's
// own on GitHub. A bad line is reported when the job ends.
func recordStepOutputs(step *pipeline.Step, opts Options, offset int64) {
	if offset < 0 || opts.state == nil {
		return
	}
	outputs, err := opts.outputs.since(offset)
	if err != nil {
		return
	}
	opts.state.mu.Lock()
	defer opts.state.mu.Unlock()
	opts.state.steps[step.ID] = outputs
}

// outcome is what happened before a job or step: the answers to the
// success() and failure() functions of `if:`. Both are false when a needed
// job was skipped or cancelled.
type outcome struct {
	success bool // everything before succeeded
	failure bool // something before failed
}

// shouldRun evaluates an `if:` condition. Without one, a step or job runs
// only when everything before it succeeded, like `if: success()`.
func shouldRun(condition string, before outcome, job *pipeline.Job, opts Options) (bool, error) {
	if condition == "" {
		return before.success, nil
	}
	e, err := expr.Compile(condition)
	if err != nil {
		return false, err
	}
	// A step that was skipped or failed left no outputs: reading one is ''.
	optional := []string{"steps."}
	for need := range job.NeedOutputs {
		optional = append(optional, "needs."+need+".outputs.")
	}
	return e.Eval(expr.Env{
		Vars:     exprVars(job, opts),
		Optional: optional,
		Funcs: map[string]func() bool{
			"success": func() bool { return before.success },
			"failure": func() bool { return before.failure },
			"always":  func() bool { return true },
		},
	})
}

// exprVars are the names `if:` expressions can use.
func exprVars(job *pipeline.Job, opts Options) map[string]string {
	vars := map[string]string{
		"event":  opts.Event,
		"branch": opts.Info.Branch,
		"tag":    opts.Info.Tag,
		"sha":    opts.Info.SHA,
		"job":    job.Name,
	}
	for key, value := range job.Matrix {
		vars["matrix."+key] = value
	}
	for name, value := range opts.Inputs {
		vars["inputs."+name] = value
	}
	for need, outputs := range job.NeedOutputs {
		for name, value := range outputs {
			vars["needs."+need+".outputs."+name] = value
		}
	}
	if st := opts.state; st != nil {
		st.mu.Lock()
		defer st.mu.Unlock()
		for id, outputs := range st.steps {
			for name, value := range outputs {
				vars["steps."+id+".outputs."+name] = value
			}
		}
	}
	return vars
}

func checkSecrets(job *pipeline.Job, values map[string]string) error {
	var missing []string
	for _, name := range job.Secrets {
		if _, ok := values[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return errcode.New(errcode.SecretMissing, "secrets not set: %s", strings.Join(missing, ", "))
	}
	return nil
}

// SecretsFromEnv picks the secrets a plan needs out of env (KEY=VALUE
// lines). Local runs use it: there, secrets are your own environment.
func SecretsFromEnv(plan *pipeline.Plan, env []string) map[string]string {
	values := map[string]string{}
	for _, kv := range env {
		if key, value, ok := strings.Cut(kv, "="); ok {
			values[key] = value
		}
	}
	found := map[string]string{}
	for _, job := range plan.Jobs {
		for _, name := range job.Secrets {
			if v, ok := values[name]; ok {
				found[name] = v
			}
		}
	}
	return found
}

// stepEnv builds a step's environment. Later layers win:
// base environment, HERO_* variables and inputs, job env (with matrix), step env,
// then the job's secrets.
func stepEnv(job *pipeline.Job, step *pipeline.Step, opts Options) []string {
	env := map[string]string{}
	for _, kv := range opts.Env {
		if key, value, ok := strings.Cut(kv, "="); ok {
			env[key] = value
		}
	}
	maps.Copy(env, heroEnv(job, opts))
	maps.Copy(env, opts.JobEnv)
	maps.Copy(env, opts.containers.serviceEnv())
	maps.Copy(env, job.Env)
	opts.state.apply(env, opts.containers.inContainer())
	maps.Copy(env, step.Env)
	for _, name := range job.Secrets { // validation keeps these apart from env
		env[name] = opts.Secrets[name]
	}

	list := make([]string, 0, len(env))
	for _, key := range slices.Sorted(maps.Keys(env)) {
		list = append(list, key+"="+env[key])
	}
	return list
}

// heroEnv is the HERO_* variables of a job's steps, and CI.
func heroEnv(job *pipeline.Job, opts Options) map[string]string {
	env := map[string]string{}
	maps.Copy(env, map[string]string{
		"CI":             "true",
		"HERO":           "true",
		"HERO_EVENT":     opts.Event,
		"HERO_SHA":       opts.Info.SHA,
		"HERO_SHORT_SHA": opts.Info.ShortSHA,
		"HERO_BRANCH":    opts.Info.Branch,
		"HERO_TAG":       opts.Info.Tag,
		"HERO_REF":       cmp.Or(opts.Info.Tag, opts.Info.Branch),
		"HERO_JOB":       job.Name,
		"HERO_JOB_ID":    job.ID,
		"HERO_WORKSPACE": opts.Dir,
	})
	if opts.outputs != nil {
		env["HERO_OUTPUT"] = opts.outputs.path
	}
	for need, outputs := range job.NeedOutputs {
		for name, value := range outputs {
			env[pipeline.NeedOutputEnv(need, name)] = value
		}
	}
	for name, value := range opts.Inputs {
		env[pipeline.InputEnvName(name)] = value
	}
	return env
}
