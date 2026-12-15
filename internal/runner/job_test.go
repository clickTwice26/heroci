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
