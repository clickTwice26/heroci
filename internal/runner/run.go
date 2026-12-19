package runner

import (
	"context"
	"maps"
	"runtime"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/artifacts"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/pipeline"
)

// JobResult is the outcome of one job.
type JobResult struct {
	ID       string        `json:"id"`
	Status   Status        `json:"status"`
	Allowed  bool          `json:"allowed_failure,omitempty"` // failed, but allow_failure is set
	Duration time.Duration `json:"duration"`
	Error    string        `json:"error,omitempty"`
	// Outputs are what the job's steps wrote to $HERO_OUTPUT.
	Outputs map[string]string `json:"outputs,omitempty"`
}

// succeeded reports whether jobs that need this one may run by default.
func (r JobResult) succeeded() bool {
	return r.Status == Success || (r.Status == Failed && r.Allowed)
}

// Result is the outcome of a whole run, with jobs in plan order.
type Result struct {
	Jobs     []JobResult   `json:"jobs"`
	Duration time.Duration `json:"duration"`
}

// OK reports whether the run passed: no job failed (unless allowed to)
// and nothing was cancelled. Skipped jobs do not fail a run.
func (r Result) OK() bool {
	for _, job := range r.Jobs {
		if (job.Status == Failed && !job.Allowed) || job.Status == Cancelled {
			return false
		}
	}
	return true
}

// Run executes plan. A job starts as soon as every job it needs has
// finished, with at most opts.Parallel jobs running at once.
func Run(ctx context.Context, plan *pipeline.Plan, opts Options) Result {
	start := time.Now()
	parallel := opts.Parallel
	if parallel <= 0 {
		parallel = runtime.NumCPU()
	}

	results := map[string]JobResult{}
	started := map[string]bool{}
	byID := map[string]*pipeline.Job{}
	for _, job := range plan.Jobs {
		byID[job.ID] = job
	}
	done := make(chan JobResult)
	running := 0

	for len(results) < len(plan.Jobs) {
		progressed := false
		for _, job := range plan.Jobs {
			if started[job.ID] || running >= parallel || !needsFinished(job, results) {
				continue
			}
			started[job.ID] = true
			progressed = true
			job.NeedOutputs = needOutputs(job, results, byID)

			if result, decided := decideWithoutRunning(ctx, job, results, opts); decided {
				results[job.ID] = result
				continue
			}
			running++
			go func() { done <- runAndTime(ctx, job, opts) }()
		}
		if progressed {
			continue // a skip may have unblocked other jobs; look again
		}
		if running == 0 {
			// Nothing runs and nothing can start: a job needs an unknown job.
			// Validated plans never get here; fail safe instead of waiting forever.
			skipUnstarted(plan, started, results, opts)
			break
		}
		result := <-done
		running--
		results[result.ID] = result
	}

	final := Result{Duration: time.Since(start)}
	for _, job := range plan.Jobs {
		final.Jobs = append(final.Jobs, results[job.ID])
	}
	return final
}

func skipUnstarted(plan *pipeline.Plan, started map[string]bool, results map[string]JobResult, opts Options) {
	for _, job := range plan.Jobs {
		if !started[job.ID] {
			opts.Log.Printf(job.ID, "✗ job can never start: it needs a job that is not in the plan")
			results[job.ID] = JobResult{ID: job.ID, Status: Failed, Error: "needs a job that is not in the plan"}
		}
	}
}

func needsFinished(job *pipeline.Job, results map[string]JobResult) bool {
	for _, need := range job.Needs {
		if _, ok := results[need]; !ok {
			return false
		}
	}
	return true
}

// decideWithoutRunning returns a result for a job that must not run:
// because the run was cancelled, its `if:` is false, or a job it needs
// did not succeed.
func decideWithoutRunning(ctx context.Context, job *pipeline.Job, results map[string]JobResult, opts Options) (JobResult, bool) {
	if ctx.Err() != nil {
		return JobResult{ID: job.ID, Status: Cancelled}, true
	}

	before := outcome{success: true}
	for _, need := range job.Needs {
		r := results[need]
		before.success = before.success && r.succeeded()
		before.failure = before.failure || (r.Status == Failed && !r.Allowed) || r.Status == Cancelled
	}

	run, err := shouldRun(job.If, before, job, opts)
	if err != nil {
		opts.Log.Printf(job.ID, "✗ cannot evaluate if: %v", err)
		return JobResult{ID: job.ID, Status: Failed, Error: err.Error()}, true
	}
	if !run {
		opts.Log.Printf(job.ID, "- job skipped")
		return JobResult{ID: job.ID, Status: Skipped}, true
	}
	return JobResult{}, false
}

func runAndTime(ctx context.Context, job *pipeline.Job, opts Options) JobResult {
	opts.Log.Printf(job.ID, "job started")
	start := time.Now()
	status, outputs, err := runHereOrThere(ctx, job, opts)
	saveArtifacts(job, status, opts)

	result := JobResult{
		ID:       job.ID,
		Status:   status,
		Allowed:  status == Failed && job.AllowFailure,
		Duration: time.Since(start),
		Outputs:  outputs,
	}
	if err != nil {
		result.Error = err.Error()
	}
	opts.Log.Printf(job.ID, "job %s in %s", status, result.Duration.Round(time.Millisecond))
	return result
}

// runHereOrThere runs a job on this machine, or through opts.Remote when
// this machine lacks a label of its runs_on.
func runHereOrThere(ctx context.Context, job *pipeline.Job, opts Options) (Status, map[string]string, error) {
	if job.IDToken {
		if opts.IDToken == nil {
			opts.Log.Printf(job.ID, "! id_token: no OIDC issuer here, so the job cannot ask for ID tokens")
		} else {
			env, release := opts.IDToken(job)
			defer release()
			opts.JobEnv = maps.Clone(opts.JobEnv)
			if opts.JobEnv == nil {
				opts.JobEnv = map[string]string{}
			}
			maps.Copy(opts.JobEnv, env)
		}
	}
	if len(job.RunsOn) == 0 || opts.Labels == nil || HasLabels(opts.Labels, job.RunsOn) {
		return RunJob(ctx, job, opts)
	}
	if opts.Remote == nil {
		err := errcode.New(errcode.NoRunner, "no machine has the labels %v (this one has %v)", job.RunsOn, opts.Labels)
		opts.Log.Printf(job.ID, "✗ %v", err)
		return Failed, nil, err
	}
	return opts.Remote(ctx, job, opts)
}

// saveArtifacts keeps the job's artifacts if its `when:` matches status.
// Failing to keep them is logged; it does not change the job's result.
func saveArtifacts(job *pipeline.Job, status Status, opts Options) {
	a := job.Artifacts
	if a == nil || opts.ArtifactDir == "" {
		return
	}
	wanted := a.When == "always" ||
		(a.When == "success" && status == Success) ||
		(a.When == "failure" && status == Failed)
	if !wanted {
		return
	}
	info, err := artifacts.Save(opts.ArtifactDir, opts.Dir, job.ID, a.Paths, a.Retention)
	if err != nil {
		opts.Log.Printf(job.ID, "! artifacts not kept: %v", err)
		return
	}
	opts.Log.Printf(job.ID, "✓ artifacts kept: %s (%d bytes, until %s)", strings.Join(a.Paths, ", "), info.Size, info.Expires.Format("2006-01-02"))
	if len(info.Missing) > 0 {
		opts.Log.Printf(job.ID, "! artifacts not found: %s", strings.Join(info.Missing, ", "))
	}
}

// needOutputs gathers the outputs of the jobs job needs, by job name. The
// variants of a matrix job share a name: when they write the same output,
// the one later in the plan wins, as on GitHub, where it is undefined.
// Every needed job has an entry, so its unwritten outputs read as empty.
func needOutputs(job *pipeline.Job, results map[string]JobResult, byID map[string]*pipeline.Job) map[string]map[string]string {
	var out map[string]map[string]string
	for _, need := range job.Needs {
		outputs := results[need].Outputs
		if out == nil {
			out = map[string]map[string]string{}
		}
		name := byID[need].Name
		if out[name] == nil {
			out[name] = map[string]string{}
		}
		maps.Copy(out[name], outputs)
	}
	return out
}
