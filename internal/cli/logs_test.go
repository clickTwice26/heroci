//go:build unix

package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

// logsServer streams two attempts of run 42's log; the run ends in final.
func logsServer(t *testing.T, final state.Run) string {
	t.Helper()
	return fakeServer(t, withHello(func(_ context.Context, method string, params json.RawMessage, send func(any) error) (any, error) {
		if method != "runs.logs" {
			return nil, errcode.New(errcode.UnsupportedRequest, "no")
		}
		var p server.LogsParams
		_ = json.Unmarshal(params, &p)
		if p.ID != 42 {
			return nil, errcode.New(errcode.RunNotFound, "run %d not found", p.ID)
		}
		for _, ev := range []server.LogEvent{
			{Attempt: 1}, {Attempt: 1, Text: "test | ok\n"},
			{Attempt: 2}, {Attempt: 2, Text: "test | ok again\n"},
		} {
			if err := send(ev); err != nil {
				return nil, err
			}
		}
		run := sampleRun
		run.State, run.Error = final, ""
		if final == state.Failed {
			run.Error = "failed jobs: test"
		}
		return server.LogsResult{Run: run}, nil
	}))
}

func TestLogs(t *testing.T) {
	env := map[string]string{"HERO_SERVER": logsServer(t, state.Success)}
	code, out, errOut := remoteCLI(t, env, "logs", "42")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if want := "test | ok\n──── attempt 2 ────\ntest | ok again\n"; out != want {
		t.Errorf("output = %q, want %q", out, want)
	}

	_, out, _ = remoteCLI(t, env, "logs", "42", "--json")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var last server.LogsResult
	if len(lines) != 5 || json.Unmarshal([]byte(lines[4]), &last) != nil || last.Run.ID != 42 {
		t.Errorf("json output:\n%s", out)
	}
}

func TestLogsFollowExitCode(t *testing.T) {
	tests := []struct {
		final    state.Run
		wantCode int
	}{
		{state.Success, ExitOK},
		{state.Skipped, ExitOK},
		{state.Failed, ExitFailure},
		{state.Cancelled, ExitFailure},
	}
	for _, tt := range tests {
		t.Run(string(tt.final), func(t *testing.T) {
			env := map[string]string{"HERO_SERVER": logsServer(t, tt.final)}
			code, _, errOut := remoteCLI(t, env, "logs", "-f", "42")
			if code != tt.wantCode {
				t.Errorf("exit %d, want %d: %s", code, tt.wantCode, errOut)
			}
			if tt.wantCode != ExitOK && !strings.Contains(errOut, "HERO-E2004") {
				t.Errorf("stderr lacks the run-failed code: %s", errOut)
			}
		})
	}
	// Without -f, the exit code does not depend on the run.
	env := map[string]string{"HERO_SERVER": logsServer(t, state.Failed)}
	if code, _, _ := remoteCLI(t, env, "logs", "42"); code != ExitOK {
		t.Errorf("logs without -f exited %d", code)
	}
}

func TestCancelAndRerun(t *testing.T) {
	target := fakeServer(t, withHello(func(_ context.Context, method string, params json.RawMessage, send func(any) error) (any, error) {
		var p server.RunID
		_ = json.Unmarshal(params, &p)
		run := sampleRun
		switch method {
		case "runs.cancel":
			if p.ID == 7 {
				return nil, errcode.New(errcode.RunFinished, "run 7 already finished: success")
			}
			run.State = state.Cancelled
			return run, nil
		case "runs.rerun":
			run.ID, run.State = 43, state.Queued
			return run, nil
		case "runs.logs":
			_ = send(server.LogEvent{Attempt: 1, Text: "rerun output\n"})
			run.ID, run.State = 43, state.Success
			return server.LogsResult{Run: run}, nil
		}
		return nil, errcode.New(errcode.UnsupportedRequest, "no")
	}))
	env := map[string]string{"HERO_SERVER": target}

	if code, out, _ := remoteCLI(t, env, "cancel", "42"); code != ExitOK || out != "run 42 cancelled\n" {
		t.Errorf("cancel: exit %d, %q", code, out)
	}
	if code, _, errOut := remoteCLI(t, env, "cancel", "7"); code != ExitFailure || !strings.Contains(errOut, "HERO-E4005") {
		t.Errorf("cancel finished run: exit %d, %s", code, errOut)
	}

	code, out, _ := remoteCLI(t, env, "rerun", "42")
	if code != ExitOK || !strings.Contains(out, "queued run 43 (rerun of 42: acme/app main@abc1234)") {
		t.Errorf("rerun: exit %d, %q", code, out)
	}
	code, out, _ = remoteCLI(t, env, "rerun", "42", "-f")
	if code != ExitOK || !strings.HasSuffix(out, "rerun output\n") {
		t.Errorf("rerun -f: exit %d, %q", code, out)
	}
	var run store.Run
	if _, out, _ := remoteCLI(t, env, "rerun", "--json", "42"); json.Unmarshal([]byte(out), &run) != nil || run.ID != 43 {
		t.Errorf("rerun --json: %q", out)
	}
}
