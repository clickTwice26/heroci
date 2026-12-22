package dashboard

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/rpc"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

// answer is a server with one failed run, one environment and one approval.
func answer(_ context.Context, method string, params json.RawMessage, send func(any) error) (any, error) {
	run := store.Run{ID: 7, Repo: "acme/app", Ref: "<script>alert(1)</script>", SHA: "abcdef1234", State: state.Failed,
		Error: "step failed", StartedAt: 1000, FinishedAt: 4000, Attempt: 2}
	switch method {
	case "runs.list":
		return []store.Run{run}, nil
	case "runs.get":
		var p server.RunID
		_ = json.Unmarshal(params, &p)
		if p.ID != 7 {
			return nil, errcode.New(errcode.RunNotFound, "run %d not found", p.ID)
		}
		return server.RunDetail{Run: run, Transitions: []store.Transition{{To: state.Queued, Actor: "webhook"}}}, nil
	case "runs.logs":
		for _, e := range []server.LogEvent{{Attempt: 1}, {Attempt: 1, Text: "\x1b[31mred\x1b[0m <b>\n"}, {Attempt: 2}, {Attempt: 2, Text: "again\n"}} {
			if err := send(e); err != nil {
				return nil, err
			}
		}
		return server.LogsResult{Run: run}, nil
	case "deploys.list":
		return []store.Deploy{{ID: 3, Repo: "acme/app", Env: "production", State: store.DeployRolledBack, SHA: "abcdef1234", RunID: 7, Error: "502"}}, nil
	case "environments.list":
		return []store.Environment{{Repo: "acme/app", Env: "production", Frozen: true, FrozenReason: "holidays"}}, nil
	case "approvals.list":
		return []store.Approval{{RunID: 7, Repo: "acme/app", Env: "staging", State: store.ApprovalPending}}, nil
	}
	return nil, errcode.New(errcode.UnsupportedRequest, "the dashboard must only read, but asked for %s", method)
}

// env is a dashboard in front of a fake server.
type env struct {
	d        *Dashboard
	connects atomic.Int32
	last     net.Conn // the server's end of the newest connection
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{}
	e.d = New("me@ci", func(context.Context) (*rpc.Client, error) {
		e.connects.Add(1)
		ours, theirs := net.Pipe()
		e.last = theirs
		t.Cleanup(func() { _ = theirs.Close() })
		go func() { _ = rpc.Serve(context.Background(), theirs, answer, slog.New(slog.DiscardHandler)) }()
		return rpc.NewClient(ours), nil
	})
	return e
}

func (e *env) get(path, key string) (int, string) {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if key != "" {
		req.AddCookie(&http.Cookie{Name: cookieName, Value: key})
	}
	rec := httptest.NewRecorder()
	e.d.Handler().ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, string(body)
}

func TestPages(t *testing.T) {
	e := newEnv(t)
	for path, want := range map[string][]string{
		"/dashboard": {"me@ci", "/dashboard/runs/7", "abcdef1", "rolled_back", "frozen: holidays",
			"hero approve 7 --env staging", "&lt;script&gt;"},
		"/dashboard?repo=acme/app": {"Runs of acme/app", "show all"},
		"/dashboard/runs/7":        {"step failed", "webhook", `data-url="/dashboard/runs/7/log"`, "3s"},
		"/dashboard/runs/7/log":    {"red <b>\n──── attempt 2 ────\nagain\n"},
	} {
		code, body := e.get(path, e.d.token)
		if code != http.StatusOK {
			t.Errorf("%s: %d\n%s", path, code, body)
		}
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s does not contain %q:\n%s", path, w, body)
			}
		}
		if strings.Contains(body, "<script>alert") {
			t.Errorf("%s runs a script from a branch name", path)
		}
	}
	if code, body := e.get("/dashboard/runs/8", e.d.token); code != http.StatusNotFound || !strings.Contains(body, "run 8 not found") {
		t.Errorf("unknown run: %d\n%s", code, body)
	}
}

func TestKey(t *testing.T) {
	e := newEnv(t)
	for _, key := range []string{"", "wrong"} {
		if code, _ := e.get("/dashboard/runs/7/log", key); code != http.StatusForbidden {
			t.Errorf("key %q: %d", key, code)
		}
	}
	if code, _ := e.get("/dashboard?key=wrong", ""); code != http.StatusForbidden {
		t.Errorf("wrong key in the URL: %d", code)
	}
	rec := httptest.NewRecorder()
	e.d.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, e.d.Path(), nil))
	cookies := rec.Result().Cookies()
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/dashboard" || len(cookies) != 1 || !cookies[0].HttpOnly {
		t.Errorf("right key: %d %v", rec.Code, rec.Header())
	}
	if e.connects.Load() != 0 {
		t.Error("connected to the server for someone without the key")
	}
}

func TestReconnects(t *testing.T) {
	e := newEnv(t)
	for range 2 {
		if code, _ := e.get("/dashboard", e.d.token); code != http.StatusOK {
			t.Fatal(code)
		}
	}
	if n := e.connects.Load(); n != 1 {
		t.Errorf("%d connections for two pages, want 1", n)
	}
	_ = e.last.Close() // the network went away
	if code, body := e.get("/dashboard", e.d.token); code != http.StatusOK {
		t.Errorf("after a lost connection: %d\n%s", code, body)
	}
}
