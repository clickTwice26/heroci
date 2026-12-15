//go:build unix

package worker

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

func TestRecover(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	sha := e.commit(passing)
	db := e.deps.DB

	// Run A: claimed once, then heroci died (still "running"), with a worktree.
	a := e.queue("acme/app", sha)
	if err := e.deps.Mirrors.Sync(ctx, "acme/app", e.src); err != nil {
		t.Fatal(err)
	}
	if err := e.deps.Mirrors.Checkout(ctx, "acme/app", sha, filepath.Join(e.deps.WorkDir, strconv.FormatInt(a.ID, 10))); err != nil {
		t.Fatal(err)
	}

	// Run B: already interrupted twice; it used up its attempts.
	b := e.queue("acme/app", sha)
	for _, m := range []store.Move{
		{From: state.Running, To: state.Interrupted},
		{From: state.Interrupted, To: state.Queued},
		{From: state.Queued, To: state.Running},
	} {
		if err := db.MoveRun(ctx, b.ID, m); err != nil {
			t.Fatal(err)
		}
	}

	got, err := Recover(ctx, e.deps, 2, quiet)
	if err != nil {
		t.Fatal(err)
	}
	want := Recovery{Interrupted: 2, Requeued: 1, GaveUp: 1, Worktrees: 1}
	if got != want {
		t.Errorf("recovery = %+v, want %+v", got, want)
	}
	if r, _ := db.Run(ctx, a.ID); r.State != state.Queued {
		t.Errorf("run A = %s, want queued for a retry", r.State)
	}
	if r, _ := db.Run(ctx, b.ID); r.State != state.Failed {
		t.Errorf("run B = %s, want failed", r.State)
	}
	if entries, _ := os.ReadDir(e.deps.WorkDir); len(entries) != 0 {
		t.Errorf("leftover worktrees: %v", entries)
	}

	// Running it again changes nothing.
	again, err := Recover(ctx, e.deps, 2, quiet)
	if err != nil || again != (Recovery{}) {
		t.Errorf("second recovery = %+v, %v; want nothing to do", again, err)
	}
}
