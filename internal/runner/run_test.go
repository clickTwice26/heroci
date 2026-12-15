//go:build unix

package runner

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/pipeline"
)

func runPipeline(t *testing.T, ctx context.Context, yml string, parallel int) (Result, string) {
	t.Helper()
	f, err := config.Parse([]byte(yml))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := pipeline.Build(f, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	opts := testOptions(t, &out)
	opts.Parallel = parallel
	return Run(ctx, plan, opts), out.String()
}

func statuses(r Result) map[string]Status {
	m := map[string]Status{}
	for _, j := range r.Jobs {
		m[j.ID] = j.Status
	}
	return m
}

func TestRunDependenciesAndSkipping(t *testing.T) {
	result, out := runPipeline(t, context.Background(), `
version: 1
jobs:
  ok:       { steps: [{run: "true"}] }
  bad:      { steps: [{run: "exit 1"}] }
  after_ok: { needs: [ok], steps: [{run: "true"}] }
  after_bad: { needs: [bad], steps: [{run: "true"}] }
  chained:  { needs: [after_bad], steps: [{run: "true"}] }
  on_failure: { needs: [bad], if: "failure()", steps: [{run: "true"}] }
  flaky:    { allow_failure: true, steps: [{run: "exit 1"}] }
  after_flaky: { needs: [flaky], steps: [{run: "true"}] }
  never:    { if: "branch == 'nope'", steps: [{run: "true"}] }
`, 0)

	want := map[string]Status{
		"ok": Success, "bad": Failed, "after_ok": Success, "after_bad": Skipped,
		"chained": Skipped, "on_failure": Success, "flaky": Failed, "after_flaky": Success,
		"never": Skipped,
	}
	got := statuses(result)
	for id, status := range want {
		if got[id] != status {
			t.Errorf("%s: status = %s, want %s", id, got[id], status)
		}
	}
	if result.OK() {
		t.Errorf("run with a failed job must not be OK\n%s", out)
	}
}

func TestRunIndependentJobsInParallel(t *testing.T) {
	start := time.Now()
	result, out := runPipeline(t, context.Background(), `
version: 1
jobs:
  a: { steps: [{run: "sleep 0.5"}] }
  b: { steps: [{run: "sleep 0.5"}] }
  c: { steps: [{run: "sleep 0.5"}] }
`, 3)
	if !result.OK() {
		t.Fatalf("run failed:\n%s", out)
	}
	if took := time.Since(start); took > 1200*time.Millisecond {
		t.Errorf("took %v; jobs did not run in parallel", took)
	}
}

func TestRunRespectsParallelLimit(t *testing.T) {
	start := time.Now()
	result, _ := runPipeline(t, context.Background(), `
version: 1
jobs:
  a: { steps: [{run: "sleep 0.3"}] }
  b: { steps: [{run: "sleep 0.3"}] }
`, 1)
	if !result.OK() {
		t.Fatal("run failed")
	}
	if took := time.Since(start); took < 600*time.Millisecond {
		t.Errorf("took %v; with parallel=1 jobs must run one after another", took)
	}
}

func TestRunCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)

	result, _ := runPipeline(t, ctx, `
version: 1
jobs:
  slow:  { steps: [{run: "sleep 30"}] }
  after: { needs: [slow], steps: [{run: "true"}] }
`, 0)
	got := statuses(result)
	if got["slow"] != Cancelled || got["after"] != Cancelled {
		t.Errorf("statuses = %v, want both cancelled", got)
	}
	if result.OK() {
		t.Error("a cancelled run must not be OK")
	}
}

func TestRunFailsSafeOnBrokenPlan(t *testing.T) {
	var out bytes.Buffer
	plan := &pipeline.Plan{Jobs: []*pipeline.Job{{ID: "orphan", Needs: []string{"missing"}, Timeout: time.Second}}}

	done := make(chan Result, 1)
	go func() { done <- Run(context.Background(), plan, testOptions(t, &out)) }()
	select {
	case result := <-done:
		if result.OK() || result.Jobs[0].Status != Failed {
			t.Errorf("result = %+v, want the orphan job failed", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run hung on a plan with an unknown dependency")
	}
}
