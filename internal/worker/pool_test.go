//go:build unix

package worker

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// waitFor polls until every run is in a final state, or fails the test.
func waitFor(t *testing.T, db *store.DB, ids []int64, timeout time.Duration) map[int64]store.Run {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		runs := map[int64]store.Run{}
		done := true
		for _, id := range ids {
			r, err := db.Run(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			runs[id] = r
			done = done && r.State.Final()
		}
		if done {
			return runs
		}
		if time.Now().After(deadline) {
			t.Fatalf("runs not finished in %v: %+v", timeout, runs)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestPoolRunsQueuedRuns(t *testing.T) {
	e := newEnv(t)
	sha := e.commit(passing)
	var ids []int64
	for range 3 {
		id, err := e.deps.DB.CreateRun(context.Background(), store.NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: sha}, "test")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}

	stop, stopNow := context.WithCancel(context.Background())
	pool := NewPool(e.deps, 2, quiet)
	finished := make(chan struct{})
	go func() { pool.Run(stop, context.Background()); close(finished) }()
	pool.Wake()

	for id, run := range waitFor(t, e.deps.DB, ids, 30*time.Second) {
		if run.State != state.Success {
			t.Errorf("run %d = %s (%s)", id, run.State, run.Error)
		}
	}
	stopNow()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("pool did not stop")
	}
}

func TestPoolGracefulStopLetsRunningRunFinish(t *testing.T) {
	e := newEnv(t)
	sha := e.commit(strings.Replace(passing, `echo "built $HERO_SHORT_SHA"`, "sleep 1", 1))
	id, err := e.deps.DB.CreateRun(context.Background(), store.NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: sha}, "test")
	if err != nil {
		t.Fatal(err)
	}

	stop, stopNow := context.WithCancel(context.Background())
	pool := NewPool(e.deps, 1, quiet)
	finished := make(chan struct{})
	go func() { pool.Run(stop, context.Background()); close(finished) }()
	pool.Wake()

	// Stop taking work as soon as the run is going.
	for {
		if r, _ := e.deps.DB.Run(context.Background(), id); r.State == state.Running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	stopNow()
	<-finished

	if r, _ := e.deps.DB.Run(context.Background(), id); r.State != state.Success {
		t.Errorf("run = %s (%s), want success: a graceful stop must not cancel it", r.State, r.Error)
	}
}

func TestPoolKillMarksRunInterrupted(t *testing.T) {
	e := newEnv(t)
	sha := e.commit(strings.Replace(passing, `echo "built $HERO_SHORT_SHA"`, "sleep 30", 1))
	id, err := e.deps.DB.CreateRun(context.Background(), store.NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: sha}, "test")
	if err != nil {
		t.Fatal(err)
	}

	stop, stopNow := context.WithCancel(context.Background())
	kill, killNow := context.WithCancel(context.Background())
	pool := NewPool(e.deps, 1, quiet)
	finished := make(chan struct{})
	go func() { pool.Run(stop, kill); close(finished) }()
	pool.Wake()

	time.Sleep(700 * time.Millisecond)
	stopNow()
	killNow()
	<-finished

	if r, _ := e.deps.DB.Run(context.Background(), id); r.State != state.Interrupted {
		t.Errorf("run = %s, want interrupted", r.State)
	}
}

func TestPoolCancelStopsOneRun(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	slow := e.commit(strings.Replace(passing, `echo "built $HERO_SHORT_SHA"`, "sleep 30", 1))
	id, err := e.deps.DB.CreateRun(ctx, store.NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: slow}, "test")
	if err != nil {
		t.Fatal(err)
	}

	stop, stopNow := context.WithCancel(ctx)
	pool := NewPool(e.deps, 1, quiet)
	finished := make(chan struct{})
	go func() { pool.Run(stop, ctx); close(finished) }()
	defer func() { stopNow(); <-finished }()
	pool.Wake()

	deadline := time.Now().Add(10 * time.Second)
	for !pool.Cancel(id, "test") {
		if time.Now().After(deadline) {
			t.Fatal("run never started")
		}
		time.Sleep(20 * time.Millisecond)
	}

	run := waitFor(t, e.deps.DB, []int64{id}, 10*time.Second)[id]
	if run.State != state.Cancelled {
		t.Errorf("run = %+v, want cancelled", run)
	}
	trail, _ := e.deps.DB.Transitions(ctx, id)
	if last := trail[len(trail)-1]; last.Reason != "cancelled by test" {
		t.Errorf("last transition = %+v", last)
	}
	if pool.Cancel(id, "test") {
		t.Error("Cancel of a finished run reported true")
	}
}

// A burst of three pushes in one concurrency group, with three workers
// (a waiting run holds its worker):
// one of the first two runs, the other is superseded, the newest runs.
func TestPoolConcurrencyGroupBuildsNewest(t *testing.T) {
	e := newEnv(t)
	sha := e.commit(`version: 1
on: { push: { branches: [main] } }
concurrency: { group: "build-${branch}" }
jobs:
  test:
    steps:
      - run: sleep 1
`)
	var ids []int64
	for range 3 {
		id, err := e.deps.DB.CreateRun(context.Background(), store.NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: sha}, "test")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}

	stop, stopNow := context.WithCancel(context.Background())
	defer stopNow()
	pool := NewPool(e.deps, 3, quiet)
	go pool.Run(stop, context.Background())
	pool.Wake()

	runs := waitFor(t, e.deps.DB, ids, 30*time.Second)
	// Which of the first two is superseded depends on timing: if one enters
	// the group first, it is built and the other waits and is superseded;
	// if all three wait together (a slow machine), both are. Either way at
	// least one is, and the newest is built.
	cancelled := 0
	for _, id := range ids[:2] {
		switch runs[id].State {
		case state.Cancelled:
			cancelled++
		case state.Success:
		default:
			t.Errorf("run %d: %s, want cancelled or success", id, runs[id].State)
		}
	}
	if cancelled == 0 || runs[ids[2]].State != state.Success {
		t.Errorf("states = %s, %s, %s; want at least one of the first two cancelled and the last a success",
			runs[ids[0]].State, runs[ids[1]].State, runs[ids[2]].State)
	}
}
