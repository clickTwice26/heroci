package worker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/artifacts"
	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/container"
	"github.com/clickTwice26/heroci/internal/deploy"
	"github.com/clickTwice26/heroci/internal/oidc"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/secrets"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/workspace"
)

// Deps is everything a worker needs.
type Deps struct {
	DB           *store.DB
	Mirrors      *workspace.Mirrors
	CloneURL     func(repo string) (url string, ok bool) // from server.yml, never from the webhook
	WorkDir      string                                  // worktrees, one per run
	LogDir       string                                  // run logs
	SkipDir      string                                  // step fingerprints, one folder per repository; "": no skipping
	CacheDir     string                                  // cache archives, one folder per repository; "": no caching
	ActionsDir   string                                  // actions steps use, shared by repositories; "": none
	IDTokens     *oidc.Issuer                            // signs ID tokens for jobs with id_token: true; nil: none
	ArtifactDir  string                                  // artifacts, one folder per run (artifacts.RunDir); "": not kept
	Labels       []string                                // this machine's labels for runs_on; nil: runs_on is not checked
	Agents       RemoteRunner                            // runs jobs this machine's labels do not match; nil: those fail
	Engine       *container.Engine                       // docker or podman for `container:` and `services:`; nil: found when needed
	ApprovalPoll time.Duration                           // how often a run waiting for approval looks; 0: once a second
	Grace        time.Duration                           // see runner.Command.Grace; 0 = default
	Deployer     *deploy.Engine                          // runs hero.yml's deploys; nil: none
	Shadow       func(repo string) bool                  // shadow mode: never deploy; nil: never in shadow mode
	// Secrets opens the named secrets of a repository; names not set are
	// left out. Nil: no secrets.
	Secrets func(ctx context.Context, repo string, names []string) (map[string]string, error)

	groups *groups // concurrency groups; set by NewPool, nil: none
}

// outcome is how a run ended, before it is written to the store.
type outcome struct {
	state  state.Run
	reason string
}

// execute runs one claimed run and reports how it ended. It never moves
// the run's state itself; the caller records the outcome.
func (d Deps) execute(ctx context.Context, run store.Run) outcome {
	logFile, err := d.openLog(run)
	if err != nil {
		return outcome{state.Failed, err.Error()}
	}
	defer func() {
		// The outcome is recorded in the database either way; a log that
		// cannot be flushed is not a reason to change it.
		_ = logFile.Sync()
		_ = logFile.Close()
	}()
	log := runner.NewLog(logFile)
	log.Printf("hero", "run %d, attempt %d: %s %s@%s", run.ID, run.Attempt, run.Repo, run.Ref, run.SHA)

	work := filepath.Join(d.WorkDir, strconv.FormatInt(run.ID, 10))
	defer func() {
		// Cleanup must happen even when ctx is cancelled.
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if err := d.Mirrors.Remove(cleanupCtx, run.Repo, work); err != nil {
			log.Printf("hero", "warning: could not remove worktree: %v", err)
		}
	}()

	result := d.prepareAndRun(ctx, run, work, log)
	log.Printf("hero", "run %s %s", result.state, result.reason)
	return result
}

func (d Deps) prepareAndRun(ctx context.Context, run store.Run, work string, log *runner.Log) outcome {
	url, ok := d.CloneURL(run.Repo)
	if !ok {
		return outcome{state.Failed, fmt.Sprintf("repository %s is not configured in server.yml", run.Repo)}
	}
	if err := d.Mirrors.Sync(ctx, run.Repo, url); err != nil {
		return failure(ctx, err)
	}
	if err := d.Mirrors.Checkout(ctx, run.Repo, run.SHA, work); err != nil {
		return failure(ctx, err)
	}

	f, err := config.Load(filepath.Join(work, config.FileName))
	if err != nil {
		return outcome{state.Failed, err.Error()}
	}
	if ok, reason := pipeline.Triggered(f, run.Event, run.Ref, run.Base); !ok {
		return outcome{state.Skipped, reason}
	}
	if ok, reason := d.changedPaths(ctx, f, run, log); !ok {
		return outcome{state.Skipped, reason}
	}
	inputs, err := pipeline.ResolveInputs(f, run.Event, run.Inputs)
	if err != nil {
		return outcome{state.Failed, err.Error()}
	}
	plan, err := pipeline.Build(f, nil)
	if err != nil {
		return outcome{state.Failed, err.Error()}
	}
	leave, stop := d.enterGroup(ctx, f, run, log)
	if stop != nil {
		return *stop
	}
	defer leave() // after the deploys too: they are part of the run
	values, err := d.openSecrets(ctx, run, f, plan)
	if err != nil {
		return failure(ctx, err)
	}
	// Before anything runs, so no line can show a value.
	log.Mask(secrets.NewMasker(slices.Collect(maps.Values(values))).Mask)

	result := runner.Run(ctx, plan, runner.Options{
		Secrets:  values,
		Dir:      work,
		Env:      SafeEnv(),
		Info:     runInfo(run),
		Event:    run.Event,
		Log:      log,
		Grace:    d.Grace,
		SkipDir:  repoDir(d.SkipDir, run.Repo),
		CacheDir: repoDir(d.CacheDir, run.Repo),
		// An action is public code at a commit: repositories share them.
		ActionsDir: d.ActionsDir,
		Repo:       run.Repo,
		RunID:      run.ID,
		// A pull request may use caches and skips, never plant them.
		CacheReadOnly: run.Event == pipeline.EventPullRequest,
		ArtifactDir:   d.artifactDir(run.ID),
		Engine:        d.Engine,
		Labels:        d.Labels,
		Remote:        d.remote(run),
		IDToken:       d.idToken(run, log),
		Inputs:        inputs,
	})
	if ctx.Err() != nil {
		return stopped(ctx)
	}
	if failed, ok := d.deployAll(ctx, f, run, work, result, log, values); !ok {
		return failed
	}
	if !result.OK() {
		return outcome{state.Failed, "failed jobs: " + strings.Join(failedJobs(result), ", ")}
	}
	return outcome{state.Success, ""}
}

// enterGroup waits until the run may go ahead in its concurrency group.
// A non-nil outcome means it must not: it was superseded or stopped.
func (d Deps) enterGroup(ctx context.Context, f *config.File, run store.Run, log *runner.Log) (leave func(), stop *outcome) {
	if f.Concurrency == nil || d.groups == nil {
		return func() {}, nil
	}
	key := groupName(f.Concurrency.Group, run.Repo, run.Ref, run.Event)
	logf := func(format string, args ...any) { log.Printf("hero", format, args...) }
	leave, err := d.groups.enter(ctx, key, run.ID, f.Concurrency.CancelInProgress, logf)
	if err != nil {
		result := outcome{state.Cancelled, err.Error()}
		if ctx.Err() != nil {
			result = stopped(ctx)
		}
		return nil, &result
	}
	return leave, nil
}

// openSecrets opens every secret the jobs and deploys of a run list.
func (d Deps) openSecrets(ctx context.Context, run store.Run, f *config.File, plan *pipeline.Plan) (map[string]string, error) {
	var names []string
	for _, job := range plan.Jobs {
		names = append(names, job.Secrets...)
	}
	for _, env := range f.Deploy {
		if env != nil {
			names = append(names, env.Secrets...)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if len(names) == 0 || d.Secrets == nil {
		return map[string]string{}, nil
	}
	return d.Secrets(ctx, run.Repo, names)
}

// failure turns an error into an outcome. If the run was stopped, the
// error is a side effect of that, not a failure of the run.
func failure(ctx context.Context, err error) outcome {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return stopped(ctx)
	}
	return outcome{state.Failed, err.Error()}
}

// cancelRequest is the cause of a run's context being cancelled because
// someone asked to cancel that run (see Pool.Cancel).
type cancelRequest struct{ by string }

func (c *cancelRequest) Error() string { return "cancelled by " + c.by }

// stopped is the outcome of a run whose context was cancelled: cancelled
// for good if someone asked, otherwise interrupted, because heroci itself
// is stopping and the run should be retried at the next start.
func stopped(ctx context.Context) outcome {
	if req, ok := errors.AsType[*cancelRequest](context.Cause(ctx)); ok {
		return outcome{state.Cancelled, req.Error()}
	}
	return outcome{state.Interrupted, "heroci stopped during the run"}
}

func failedJobs(result runner.Result) []string {
	var ids []string
	for _, job := range result.Jobs {
		if (job.Status == runner.Failed && !job.Allowed) || job.Status == runner.Cancelled {
			ids = append(ids, job.ID)
		}
	}
	return ids
}

// LogPath is where the log of one attempt of a run is written.
func LogPath(logDir string, runID int64, attempt int) string {
	return filepath.Join(logDir, strconv.FormatInt(runID, 10), fmt.Sprintf("attempt-%d.log", attempt))
}

func (d Deps) openLog(run store.Run) (*os.File, error) {
	path := LogPath(d.LogDir, run.ID, run.Attempt)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o640) //nolint:gosec // path is built from numeric IDs
}

// SafeEnv is the environment builds and deploys start from. It passes only what tools
// need to work, never the daemon's whole environment, which may hold secrets.
func SafeEnv() []string {
	var env []string
	for _, key := range []string{"PATH", "HOME", "USER", "LANG", "LC_ALL", "TMPDIR", "TZ"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	return env
}

// repoDir is repo's own folder under base, for step fingerprints and
// caches: one repository can never make another's steps skip or read
// another's cache. "" when base is "".
func repoDir(base, repo string) string {
	if base == "" || !workspace.ValidRepo(repo) {
		return ""
	}
	return filepath.Join(base, filepath.FromSlash(repo))
}

// RemoteRunner runs a job on another machine (a hero agent).
type RemoteRunner interface {
	Run(ctx context.Context, run store.Run, job *pipeline.Job, opts runner.Options) (runner.Status, map[string]string, error)
}

func (d Deps) remote(run store.Run) func(context.Context, *pipeline.Job, runner.Options) (runner.Status, map[string]string, error) {
	if d.Agents == nil {
		return nil
	}
	return func(ctx context.Context, job *pipeline.Job, opts runner.Options) (runner.Status, map[string]string, error) {
		return d.Agents.Run(ctx, run, job, opts)
	}
}

// grantBackstop ends a job's ID token grant if it is never revoked. A job
// may wait long for an agent; the runner revokes the grant when the job
// ends, and a restart forgets every grant.
const grantBackstop = 24 * time.Hour

// idToken grants the jobs of run that ask for them ID tokens. Shadow runs
// get none: shadow mode never deploys, and a cloud login could.
func (d Deps) idToken(run store.Run, log *runner.Log) func(*pipeline.Job) (map[string]string, func()) {
	if d.IDTokens == nil {
		return nil
	}
	return func(job *pipeline.Job) (map[string]string, func()) {
		if d.Shadow != nil && d.Shadow(run.Repo) {
			log.Printf(job.ID, "! id_token: shadow runs get no ID tokens")
			return nil, func() {}
		}
		info := runInfo(run)
		token, revoke := d.IDTokens.Grant(oidc.Job{
			Repo: run.Repo, Ref: cmp.Or(info.Tag, info.Branch), Tag: info.Tag != "", SHA: run.SHA,
			Event: pipeline.GitHubEvent(run.Event), RunID: run.ID, Attempt: run.Attempt, JobID: job.ID,
		}, grantBackstop)
		log.AddMask(token)
		url := d.IDTokens.RequestURL()
		return map[string]string{
			"ACTIONS_ID_TOKEN_REQUEST_URL": url, "ACTIONS_ID_TOKEN_REQUEST_TOKEN": token,
			"HERO_OIDC_REQUEST_URL": url, "HERO_OIDC_REQUEST_TOKEN": token,
		}, revoke
	}
}

func (d Deps) artifactDir(runID int64) string {
	if d.ArtifactDir == "" {
		return ""
	}
	return artifacts.RunDir(d.ArtifactDir, runID)
}

// runInfo describes the commit a run builds. A tag run's ref is the tag.
func runInfo(run store.Run) workspace.Info {
	info := workspace.Info{SHA: run.SHA, ShortSHA: run.SHA[:min(7, len(run.SHA))], Branch: run.Ref}
	if run.Event == pipeline.EventTag {
		info.Branch, info.Tag = "", run.Ref
	}
	return info
}
