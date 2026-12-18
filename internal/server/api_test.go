package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/worker"
)

// fakePool pretends to run runs: Cancel moves the run to cancelled, as
// the real pool's worker would.
type fakePool struct {
	t       *testing.T
	db      *store.DB
	running map[int64]bool
}

func (p *fakePool) Cancel(id int64, by string) bool {
	if !p.running[id] {
		return false
	}
	if err := p.db.MoveRun(context.Background(), id, store.Move{From: state.Running, To: state.Cancelled, Actor: "worker", Reason: "cancelled by " + by}); err != nil {
		p.t.Error(err)
	}
	return true
}

type apiEnv struct {
	api   *api
	db    *store.DB
	pool  *fakePool
	wakes int
}

func newAPIEnv(t *testing.T) *apiEnv {
	t.Helper()
	cfg, err := LoadConfig(writeConfig(t, minimalServerConfig, 0o600))
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	e := &apiEnv{db: db, pool: &fakePool{t: t, db: db, running: map[int64]bool{}}}
	e.api = &api{cfg: cfg, version: "test", db: db, pool: e.pool, wake: func() { e.wakes++ }, logDir: t.TempDir(), poll: 5 * time.Millisecond, logger: quiet}
	return e
}

func (e *apiEnv) queue(t *testing.T, repo string) int64 {
	t.Helper()
	id, err := e.db.CreateRun(context.Background(), store.NewRun{Repo: repo, Event: "push", Ref: "main", SHA: "abc123"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *apiEnv) start(t *testing.T) store.Run {
	t.Helper()
	run, ok, err := e.db.ClaimNextRun(context.Background(), "worker")
	if err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}
	e.pool.running[run.ID] = true
	return run
}

func (e *apiEnv) finish(t *testing.T, id int64, to state.Run) {
	t.Helper()
	if err := e.db.MoveRun(context.Background(), id, store.Move{From: state.Running, To: to, Actor: "worker"}); err != nil {
		t.Fatal(err)
	}
}

// call sends a request as the rpc layer would and decodes the result.
func (e *apiEnv) call(t *testing.T, method string, params, result any) error {
	t.Helper()
	raw, _ := json.Marshal(params)
	out, err := e.api.handle(context.Background(), method, raw, func(any) error { return nil })
	if err == nil && result != nil {
		data, _ := json.Marshal(out)
		if err := json.Unmarshal(data, result); err != nil {
			t.Fatal(err)
		}
	}
	return err
}

func wantCode(t *testing.T, err error, want errcode.Code) {
	t.Helper()
	if got, _ := errcode.Of(err); got != want {
		t.Errorf("error = %v, want code %s", err, want)
	}
}

func TestAPIHelloAndList(t *testing.T) {
	e := newAPIEnv(t)
	var hello Hello
	if err := e.call(t, "hello", nil, &hello); err != nil || hello.Version != "test" || hello.Protocol != 1 {
		t.Errorf("hello = %+v, %v", hello, err)
	}

	raw, _ := e.api.handle(context.Background(), "runs.list", nil, nil)
	if data, _ := json.Marshal(raw); string(data) != "[]" {
		t.Errorf("empty list = %s, want []", data)
	}
	e.queue(t, "acme/app")
	e.queue(t, "acme/app")
	var runs []store.Run
	if err := e.call(t, "runs.list", store.RunFilter{Limit: 1}, &runs); err != nil || len(runs) != 1 || runs[0].ID != 2 {
		t.Errorf("list = %+v, %v", runs, err)
	}
	wantCode(t, e.call(t, "runs.nope", nil, nil), errcode.UnsupportedRequest)
}

func TestAPIGet(t *testing.T) {
	e := newAPIEnv(t)
	id := e.queue(t, "acme/app")
	var d RunDetail
	if err := e.call(t, "runs.get", RunID{ID: id}, &d); err != nil || d.Run.ID != id || len(d.Transitions) != 1 {
		t.Errorf("get = %+v, %v", d, err)
	}
	wantCode(t, e.call(t, "runs.get", RunID{ID: 99}, nil), errcode.RunNotFound)
}

func TestAPICancel(t *testing.T) {
	e := newAPIEnv(t)

	queued := e.queue(t, "acme/app")
	var run store.Run
	if err := e.call(t, "runs.cancel", RunID{ID: queued}, &run); err != nil || run.State != state.Cancelled {
		t.Errorf("cancel queued = %+v, %v", run, err)
	}
	wantCode(t, e.call(t, "runs.cancel", RunID{ID: queued}, nil), errcode.RunFinished)

	running := e.queue(t, "acme/app")
	e.start(t)
	if err := e.call(t, "runs.cancel", RunID{ID: running}, &run); err != nil || run.State != state.Cancelled {
		t.Errorf("cancel running = %+v, %v", run, err)
	}
	wantCode(t, e.call(t, "runs.cancel", RunID{ID: 99}, nil), errcode.RunNotFound)
}

func TestAPIRerun(t *testing.T) {
	e := newAPIEnv(t)
	id := e.queue(t, "acme/app")
	var run store.Run
	if err := e.call(t, "runs.rerun", RunID{ID: id}, &run); err != nil {
		t.Fatal(err)
	}
	if run.ID == id || run.State != state.Queued || run.SHA != "abc123" || e.wakes != 1 {
		t.Errorf("rerun = %+v, wakes %d", run, e.wakes)
	}

	gone := e.queue(t, "acme/removed")
	wantCode(t, e.call(t, "runs.rerun", RunID{ID: gone}, nil), errcode.ServerConfig)
}

// collectLogs runs runs.logs and returns the streamed events.
func (e *apiEnv) collectLogs(t *testing.T, p LogsParams) ([]LogEvent, LogsResult) {
	t.Helper()
	var events []LogEvent
	raw, _ := json.Marshal(p)
	out, err := e.api.handle(context.Background(), "runs.logs", raw, func(ev any) error {
		events = append(events, ev.(LogEvent))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return events, out.(LogsResult)
}

func text(events []LogEvent) string {
	var b strings.Builder
	for _, ev := range events {
		b.WriteString(ev.Text)
	}
	return b.String()
}

func (e *apiEnv) appendLog(t *testing.T, id int64, attempt int, s string) {
	t.Helper()
	path := worker.LogPath(e.api.logDir, id, attempt)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func TestAPILogs(t *testing.T) {
	e := newAPIEnv(t)
	id := e.queue(t, "acme/app")
	e.start(t)
	e.appendLog(t, id, 1, "line one\npartial")

	events, res := e.collectLogs(t, LogsParams{ID: id})
	if got := text(events); got != "line one\npartial" || res.Run.State != state.Running {
		t.Errorf("logs = %q, run %s", got, res.Run.State)
	}
	if events[0].Attempt != 1 || events[0].Text != "" {
		t.Errorf("first event should announce the attempt: %+v", events[0])
	}
}

func TestAPILogsFollow(t *testing.T) {
	e := newAPIEnv(t)
	id := e.queue(t, "acme/app")
	e.start(t)
	e.appendLog(t, id, 1, "first\n")

	go func() {
		time.Sleep(30 * time.Millisecond)
		e.appendLog(t, id, 1, "second\nno newline at the end")
		e.finish(t, id, state.Success)
	}()
	events, res := e.collectLogs(t, LogsParams{ID: id, Follow: true})
	if got := text(events); got != "first\nsecond\nno newline at the end" || res.Run.State != state.Success {
		t.Errorf("followed logs = %q, run %s", got, res.Run.State)
	}
}

func TestAPILogsFollowsRetries(t *testing.T) {
	e := newAPIEnv(t)
	ctx := context.Background()
	id := e.queue(t, "acme/app")
	e.start(t)
	e.appendLog(t, id, 1, "attempt one\n")
	for _, m := range []store.Move{
		{From: state.Running, To: state.Interrupted, Actor: "recovery"},
		{From: state.Interrupted, To: state.Queued, Actor: "recovery"},
	} {
		if err := e.db.MoveRun(ctx, id, m); err != nil {
			t.Fatal(err)
		}
	}
	e.start(t)
	e.appendLog(t, id, 2, "attempt two\n")
	e.finish(t, id, state.Success)

	events, _ := e.collectLogs(t, LogsParams{ID: id, Follow: true})
	var attempts []int
	for _, ev := range events {
		if ev.Text == "" {
			attempts = append(attempts, ev.Attempt)
		}
	}
	if got := text(events); got != "attempt one\nattempt two\n" || len(attempts) != 2 {
		t.Errorf("logs = %q, announced attempts %v", got, attempts)
	}
}

func TestCompleteLines(t *testing.T) {
	if got := string(completeLines([]byte("a\nb\nhalf"))); got != "a\nb\n" {
		t.Errorf("got %q", got)
	}
	if got := completeLines([]byte("no newline yet")); got != nil {
		t.Errorf("got %q, want nil", got)
	}
	// A full chunk without newline ending in the middle of "é" (2 bytes).
	long := append([]byte(strings.Repeat("x", logChunk-1)), "é"[0])
	if got := completeLines(long); len(got) != logChunk-1 {
		t.Errorf("cut at %d, want %d", len(got), logChunk-1)
	}
}

func TestAPIEnvironments(t *testing.T) {
	e := newAPIEnv(t)
	var env store.Environment
	if err := e.call(t, "environments.freeze", EnvParams{Repo: "acme/app", Env: "production", Reason: "incident"}, &env); err != nil {
		t.Fatal(err)
	}
	if !env.Frozen || env.FrozenReason != "incident" {
		t.Errorf("frozen = %+v", env)
	}
	var envs []store.Environment
	if err := e.call(t, "environments.list", nil, &envs); err != nil || len(envs) != 1 {
		t.Errorf("list = %+v, %v", envs, err)
	}
	if err := e.call(t, "environments.unfreeze", EnvParams{Repo: "acme/app", Env: "production"}, &env); err != nil || env.Frozen {
		t.Errorf("unfreeze = %+v, %v", env, err)
	}
	wantCode(t, e.call(t, "environments.freeze", EnvParams{Repo: "acme/nope", Env: "production"}, nil), errcode.ServerConfig)
	wantCode(t, e.call(t, "environments.freeze", EnvParams{Repo: "acme/app", Env: "../x"}, nil), errcode.Usage)

	var deploys []store.Deploy
	if err := e.call(t, "deploys.list", store.DeployFilter{Env: "production"}, &deploys); err != nil || deploys == nil {
		t.Errorf("deploys = %v, %v", deploys, err)
	}
}

func TestAPIReasonsAreAudited(t *testing.T) {
	e := newAPIEnv(t)
	id := e.queue(t, "acme/app")
	var run store.Run
	if err := e.call(t, "runs.rerun", RunID{ID: id, Reason: "flaky test"}, &run); err != nil {
		t.Fatal(err)
	}
	if err := e.call(t, "runs.cancel", RunID{ID: run.ID, Reason: "wrong commit"}, nil); err != nil {
		t.Fatal(err)
	}
	trail, _ := e.db.Transitions(context.Background(), run.ID)
	if len(trail) != 2 || trail[0].Reason != "flaky test" || trail[1].Reason != "wrong commit" || trail[1].Actor != "cli" {
		t.Errorf("trail = %+v", trail)
	}
}
