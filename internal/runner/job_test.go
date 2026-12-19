//go:build unix

package runner

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/workspace"
)

func testOptions(t *testing.T, out *bytes.Buffer) Options {
	t.Helper()
	return Options{
		Dir:   t.TempDir(),
		Env:   []string{"PATH=" + os.Getenv("PATH")},
		Info:  workspace.Info{SHA: "abc123", ShortSHA: "abc123", Branch: "main"},
		Event: "manual",
		Log:   NewLog(out),
		Grace: 200 * time.Millisecond,
	}
}

func step(name, run string) pipeline.Step {
	return pipeline.Step{Name: name, Run: run, Timeout: 10 * time.Second}
}

func TestRunJob(t *testing.T) {
	tests := []struct {
		name       string
		steps      []pipeline.Step
		wantStatus Status
		wantOut    []string
		notOut     []string
	}{
		{
			name:       "steps run in order with HERO variables",
			steps:      []pipeline.Step{step("one", `echo "first $HERO_BRANCH"`), step("two", `echo "second $HERO_JOB_ID"`)},
			wantStatus: Success,
			wantOut:    []string{"first main", "second job[os=linux]", "✓ one", "✓ two"},
		},
		{
			name:       "a failure skips later steps",
			steps:      []pipeline.Step{step("bad", "exit 1"), step("after", "echo nope")},
			wantStatus: Failed,
			wantOut:    []string{"✗ bad", "- skipped: after"},
			notOut:     []string{"nope"},
		},
		{
			name: "if: failure() and always() still run",
			steps: []pipeline.Step{
				step("bad", "exit 1"),
				{Name: "report", Run: "echo reporting", If: "failure()", Timeout: time.Second},
				{Name: "cleanup", Run: "echo cleaning", If: "always()", Timeout: time.Second},
			},
			wantStatus: Failed,
			wantOut:    []string{"reporting", "cleaning"},
		},
		{
			name: "allowed failure does not fail the job",
			steps: []pipeline.Step{
				{Name: "flaky", Run: "exit 1", AllowFailure: true, Timeout: time.Second},
				step("next", "echo still running"),
			},
			wantStatus: Success,
			wantOut:    []string{"! flaky failed, allowed", "still running"},
		},
		{
			name:       "if: uses matrix and branch",
			steps:      []pipeline.Step{{Name: "linux only", Run: "echo on linux", If: "matrix.os == 'linux' && branch == 'main'", Timeout: time.Second}},
			wantStatus: Success,
			wantOut:    []string{"on linux"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			job := &pipeline.Job{
				ID: "job[os=linux]", Name: "job", Matrix: pipeline.Combination{"os": "linux"},
				Timeout: 30 * time.Second, Steps: tt.steps,
			}
			status, _ := runJob(context.Background(), job, testOptions(t, &out))
			if status != tt.wantStatus {
				t.Errorf("status = %s, want %s\n%s", status, tt.wantStatus, out.String())
			}
			for _, want := range tt.wantOut {
				if !strings.Contains(out.String(), want) {
					t.Errorf("output does not contain %q:\n%s", want, out.String())
				}
			}
			for _, unwanted := range tt.notOut {
				if strings.Contains(out.String(), unwanted) {
					t.Errorf("output contains %q:\n%s", unwanted, out.String())
				}
			}
		})
	}
}

func TestRunJobTimeout(t *testing.T) {
	var out bytes.Buffer
	job := &pipeline.Job{ID: "slow", Timeout: 300 * time.Millisecond, Steps: []pipeline.Step{step("sleep", "sleep 30")}}
	status, err := runJob(context.Background(), job, testOptions(t, &out))
	if status != Failed {
		t.Fatalf("status = %s", status)
	}
	if code, _ := errcode.Of(err); code != errcode.StepTimeout {
		t.Errorf("code = %q, want %s", code, errcode.StepTimeout)
	}
}

func TestStepEnvLayers(t *testing.T) {
	job := &pipeline.Job{Name: "j", ID: "j", Env: map[string]string{"A": "job", "B": "job"}}
	st := &pipeline.Step{Env: map[string]string{"B": "step"}}
	opts := Options{Env: []string{"A=base", "KEEP=yes", "HERO_SHA=overridden"}, Info: workspace.Info{SHA: "real"}}

	env := strings.Join(stepEnv(job, st, opts), " ")
	for _, want := range []string{"A=job", "B=step", "KEEP=yes", "HERO_SHA=real", "CI=true"} {
		if !strings.Contains(env, want) {
			t.Errorf("env %q does not contain %q", env, want)
		}
	}
}

func TestJobGetsOnlyItsSecrets(t *testing.T) {
	var out bytes.Buffer
	opts := testOptions(t, &out)
	opts.Secrets = map[string]string{"DB": "postgres://x", "OTHER": "nope"}
	job := &pipeline.Job{ID: "j", Name: "j", Timeout: time.Minute, Secrets: []string{"DB"},
		Steps: []pipeline.Step{step("show", `echo "db=${DB:-unset} other=${OTHER:-unset}"`)}}
	if status, err := runJob(context.Background(), job, opts); status != Success {
		t.Fatalf("status %v: %v\n%s", status, err, out.String())
	}
	if !strings.Contains(out.String(), "db=postgres://x other=unset") {
		t.Errorf("log:\n%s", out.String())
	}
}

func TestMissingSecretFailsTheJobBeforeAnyStep(t *testing.T) {
	var out bytes.Buffer
	opts := testOptions(t, &out)
	job := &pipeline.Job{ID: "j", Name: "j", Timeout: time.Minute, Secrets: []string{"DB", "KEY"},
		Steps: []pipeline.Step{step("never", "echo ran")}}
	status, err := runJob(context.Background(), job, opts)
	if code, _ := errcode.Of(err); status != Failed || code != errcode.SecretMissing || !strings.Contains(err.Error(), "DB, KEY") {
		t.Errorf("status %v, err %v", status, err)
	}
	if strings.Contains(out.String(), "ran") {
		t.Error("a step ran without its secrets")
	}
}

func TestSecretsFromEnv(t *testing.T) {
	plan := &pipeline.Plan{Jobs: []*pipeline.Job{{Secrets: []string{"DB", "MISSING"}}}}
	got := SecretsFromEnv(plan, []string{"DB=x=y", "PATH=/bin"})
	if len(got) != 1 || got["DB"] != "x=y" {
		t.Errorf("got %v", got)
	}
}

func TestInputsReachStepsAndConditions(t *testing.T) {
	var out bytes.Buffer
	opts := testOptions(t, &out)
	opts.Inputs = map[string]string{"level": "full"}
	job := &pipeline.Job{ID: "j", Name: "j", Timeout: 10 * time.Second, Steps: []pipeline.Step{
		step("env", `echo "level=$HERO_INPUT_LEVEL"`),
		{Name: "full only", Run: "echo running-full", If: "inputs.level == 'full'", Timeout: time.Second},
		{Name: "quick only", Run: "echo running-quick", If: "inputs.level == 'quick'", Timeout: time.Second},
	}}
	if status, err := runJob(context.Background(), job, opts); status != Success {
		t.Fatalf("status = %s, %v", status, err)
	}
	for _, want := range []string{"level=full", "running-full", "- skipped: quick only"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, out.String())
		}
	}
}

func TestRunsOnPicksTheMachine(t *testing.T) {
	var out bytes.Buffer
	opts := testOptions(t, &out)
	opts.Labels = []string{"linux", "amd64"}
	job := &pipeline.Job{ID: "gpu", Name: "gpu", Timeout: time.Minute, RunsOn: []string{"gpu"},
		Steps: []pipeline.Step{step("touch", "touch here")}}

	status, _, err := runHereOrThere(context.Background(), job, opts)
	if code, _ := errcode.Of(err); status != Failed || code != errcode.NoRunner {
		t.Errorf("no remote: %v, %v", status, err)
	}
	var sent string
	opts.Remote = func(_ context.Context, j *pipeline.Job, _ Options) (Status, map[string]string, error) {
		sent = j.ID
		return Success, nil, nil
	}
	if status, _, _ := runHereOrThere(context.Background(), job, opts); status != Success || sent != "gpu" {
		t.Errorf("remote: %v, sent %q", status, sent)
	}
	job.RunsOn = []string{"linux"}
	sent = ""
	if status, _, _ := runHereOrThere(context.Background(), job, opts); status != Success || sent != "" {
		t.Errorf("local labels match: status %v, sent %q", status, sent)
	}
}
