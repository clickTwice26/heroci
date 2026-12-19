//go:build unix

package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

var sampleRun = store.Run{
	ID: 42, Repo: "acme/app", Event: "push", Ref: "main", SHA: "abc1234def", State: state.Failed,
	Attempt: 1, Error: "failed jobs: test", Parent: 40, CreatedAt: 1, StartedAt: 1_000, FinishedAt: 73_000,
}

// runsServer answers runs.list and runs.get with sampleRun.
func runsServer(t *testing.T) string {
	t.Helper()
	return fakeServer(t, withHello(func(_ context.Context, method string, params json.RawMessage, _ func(any) error) (any, error) {
		switch method {
		case "runs.list":
			var f store.RunFilter
			_ = json.Unmarshal(params, &f)
			if f.Repo == "acme/empty" {
				return []store.Run{}, nil
			}
			return []store.Run{sampleRun}, nil
		case "runs.get":
			var p server.RunID
			_ = json.Unmarshal(params, &p)
			if p.ID != 42 {
				return nil, errcode.New(errcode.RunNotFound, "run %d not found", p.ID)
			}
			return server.RunDetail{Run: sampleRun, Transitions: []store.Transition{
				{To: state.Queued, Actor: "webhook", At: 1},
				{From: state.Queued, To: state.Running, Actor: "worker-1", At: 1_000},
			}}, nil
		}
		return nil, errcode.New(errcode.UnsupportedRequest, "no")
	}))
}

func TestStatusList(t *testing.T) {
	env := map[string]string{"HERO_SERVER": runsServer(t)}
	code, out, errOut := remoteCLI(t, env, "status")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"RUN", "42", "failed", "acme/app", "abc1234", "1m12s"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	_, out, _ = remoteCLI(t, env, "status", "--repo", "acme/empty")
	if !strings.Contains(out, "no runs yet") {
		t.Errorf("empty list output: %q", out)
	}

	_, out, _ = remoteCLI(t, env, "status", "--json")
	var runs []store.Run
	if err := json.Unmarshal([]byte(out), &runs); err != nil || len(runs) != 1 || runs[0].ID != 42 {
		t.Errorf("json = %s (%v)", out, err)
	}
}

func TestStatusOneRun(t *testing.T) {
	env := map[string]string{"HERO_SERVER": runsServer(t)}
	// The flag after the run number still counts.
	code, out, errOut := remoteCLI(t, env, "status", "#42", "--json")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var d server.RunDetail
	if err := json.Unmarshal([]byte(out), &d); err != nil || d.Run.ID != 42 || len(d.Transitions) != 2 {
		t.Errorf("json = %s (%v)", out, err)
	}

	_, out, _ = remoteCLI(t, env, "status", "42")
	for _, want := range []string{"run 42", "after", "run 40 (on.after)", "failed jobs: test", "history", "new → queued", "queued → running", "worker-1"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	code, _, errOut = remoteCLI(t, env, "status", "7")
	if code != ExitFailure || !strings.Contains(errOut, "HERO-E4004") {
		t.Errorf("unknown run: exit %d, %s", code, errOut)
	}
	code, _, _ = remoteCLI(t, env, "status", "abc")
	if code != ExitUsage {
		t.Errorf("bad run number: exit %d", code)
	}
}

func TestAgo(t *testing.T) {
	now := time.UnixMilli(10 * 24 * 3600 * 1000)
	for ms, want := range map[int64]string{
		0:                              "-",
		now.UnixMilli() - 5_000:        "just now",
		now.UnixMilli() - 3*60_000:     "3m ago",
		now.UnixMilli() - 5*3_600_000:  "5h ago",
		now.UnixMilli() - 3*86_400_000: "3d ago",
	} {
		if got := ago(ms, now); got != want {
			t.Errorf("ago(%d) = %q, want %q", ms, got, want)
		}
	}
}
