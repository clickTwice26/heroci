package store

import (
	"context"
	"errors"
	"testing"

	"github.com/clickTwice26/heroci/internal/state"
)

// finish queues a run of repo and moves it to end.
func finish(t *testing.T, db *DB, repo string, end state.Run, parent int64) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := db.CreateRun(ctx, NewRun{Repo: repo, Event: "push", Ref: "main", SHA: "abc", Parent: parent}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.ClaimNextRun(ctx, "w"); err != nil {
		t.Fatal(err)
	}
	if err := db.MoveRun(ctx, id, Move{From: state.Running, To: end, Actor: "w"}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRunsFinished(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	start, _ := db.LastTransition(ctx)
	ok := finish(t, db, "acme/lib", state.Success, 0)
	finish(t, db, "acme/other", state.Success, 0)
	bad := finish(t, db, "acme/lib", state.Failed, 0)
	finish(t, db, "acme/lib", state.Cancelled, 0)
	last, _ := db.LastTransition(ctx)

	got, err := db.RunsFinished(ctx, start, last, []string{"acme/lib"})
	if err != nil || len(got) != 2 || got[0].Run.ID != ok || got[1].Run.ID != bad || got[0].Transition >= got[1].Transition {
		t.Fatalf("finished = %+v, %v", got, err)
	}
	if got, _ := db.RunsFinished(ctx, got[0].Transition, last, []string{"acme/lib"}); len(got) != 1 {
		t.Errorf("after the first: %+v", got)
	}
	if got, _ := db.RunsFinished(ctx, start, last, nil); got != nil {
		t.Errorf("no repos: %+v", got)
	}
}

func TestDepth(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	a := finish(t, db, "acme/a", state.Success, 0)
	b := finish(t, db, "acme/b", state.Success, a)
	c := finish(t, db, "acme/c", state.Success, b)
	for id, want := range map[int64]int{a: 0, b: 1, c: 2} {
		if got, err := db.Depth(ctx, id, 5); err != nil || got != want {
			t.Errorf("depth of %d = %d, %v; want %d", id, got, err, want)
		}
	}
	if got, _ := db.Depth(ctx, c, 1); got != 1 {
		t.Errorf("limited depth = %d", got)
	}
	if r, _ := db.Run(ctx, b); r.Parent != a {
		t.Errorf("parent = %d", r.Parent)
	}
}

func TestRecordAfterCheck(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	if _, seen, _ := db.AfterChecked(ctx, "acme/app"); seen {
		t.Fatal("seen before any check")
	}
	if _, err := db.RecordAfterCheck(ctx, AfterCheck{Repo: "acme/app", Last: 5}); err != nil {
		t.Fatal(err)
	}
	run := &NewRun{Repo: "acme/app", Event: "after", Ref: "main", SHA: "abc", Parent: 1}
	id, err := db.RecordAfterCheck(ctx, AfterCheck{Repo: "acme/app", Seen: true, Previous: 5, Last: 9, Run: run})
	if err != nil || id == 0 {
		t.Fatalf("record = %d, %v", id, err)
	}
	if last, _, _ := db.AfterChecked(ctx, "acme/app"); last != 9 {
		t.Errorf("cursor = %d", last)
	}
	// A second server process with the old cursor must not queue again.
	if _, err := db.RecordAfterCheck(ctx, AfterCheck{Repo: "acme/app", Seen: true, Previous: 5, Last: 9, Run: run}); !errors.Is(err, ErrConflict) {
		t.Errorf("stale check: %v", err)
	}
	if runs, _ := db.ListRuns(ctx, RunFilter{Repo: "acme/app"}); len(runs) != 1 {
		t.Errorf("runs = %d", len(runs))
	}
}
