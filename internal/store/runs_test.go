package store

import (
	"context"
	"errors"
	"testing"

	"github.com/clickTwice26/heroci/internal/state"
)

func createRun(t *testing.T, db *DB) int64 {
	t.Helper()
	id, err := db.CreateRun(context.Background(), NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: "abc"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRunLifeCycle(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	id := createRun(t, db)

	steps := []Move{
		{From: state.Queued, To: state.Running, Actor: "worker"},
		{From: state.Running, To: state.Interrupted, Actor: "recovery", Reason: "hero restarted"},
		{From: state.Interrupted, To: state.Queued, Actor: "recovery"},
		{From: state.Queued, To: state.Running, Actor: "worker"},
		{From: state.Running, To: state.Failed, Actor: "worker", Reason: "job test failed"},
	}
	for _, m := range steps {
		if err := db.MoveRun(ctx, id, m); err != nil {
			t.Fatalf("%s → %s: %v", m.From, m.To, err)
		}
	}

	run, err := db.Run(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if run.State != state.Failed || run.Attempt != 2 || run.Error != "job test failed" {
		t.Errorf("run = %+v", run)
	}
	if run.StartedAt == 0 || run.FinishedAt == 0 {
		t.Errorf("times not set: %+v", run)
	}

	trail, err := db.Transitions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(trail) != len(steps)+1 || trail[0].To != state.Queued || trail[2].Reason != "hero restarted" {
		t.Errorf("audit trail = %+v", trail)
	}
}

func TestMoveRunRefusesIllegalMoves(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	id := createRun(t, db)

	if err := db.MoveRun(ctx, id, Move{From: state.Queued, To: state.Success}); err == nil {
		t.Error("queued → success must be refused")
	}
	// Wrong "from": another worker already took the run.
	err := db.MoveRun(ctx, id, Move{From: state.Running, To: state.Success})
	if !errors.Is(err, ErrConflict) {
		t.Errorf("err = %v, want ErrConflict", err)
	}
	if run, _ := db.Run(ctx, id); run.State != state.Queued {
		t.Errorf("state = %s, want it unchanged", run.State)
	}
}

func TestRunsInState(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	first, second := createRun(t, db), createRun(t, db)
	if err := db.MoveRun(ctx, second, Move{From: state.Queued, To: state.Running}); err != nil {
		t.Fatal(err)
	}

	queued, err := db.RunsInState(ctx, state.Queued)
	if err != nil || len(queued) != 1 || queued[0].ID != first {
		t.Errorf("queued = %+v, %v", queued, err)
	}
	if _, err := db.Run(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestClaimNextRunTakesOldestFirst(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	first, second := createRun(t, db), createRun(t, db)

	for _, want := range []int64{first, second} {
		run, ok, err := db.ClaimNextRun(ctx, "worker-1")
		if err != nil || !ok || run.ID != want || run.State != state.Running || run.Attempt != 1 {
			t.Fatalf("claim = %+v, %v, %v; want run %d running", run, ok, err, want)
		}
	}
	if _, ok, err := db.ClaimNextRun(ctx, "worker-1"); ok || err != nil {
		t.Fatalf("empty queue: ok=%v err=%v", ok, err)
	}
}
