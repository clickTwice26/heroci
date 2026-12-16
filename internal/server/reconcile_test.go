package server

import (
	"context"
	"errors"
	"testing"

	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

func TestReconcileFindsMissedPushes(t *testing.T) {
	ctx := context.Background()
	e := newIntakeEnv(t)
	remote := map[string]string{"main": "m2", "dev": "d1", "never-built": "n1"}
	wakes := 0
	r := &reconciler{
		cfg: e.intake.cfg, db: e.db, logger: quiet, wake: func() { wakes++ },
		heads: func(context.Context, string) (map[string]string, error) { return remote, nil },
	}
	for _, n := range []store.NewRun{
		{Repo: "acme/app", Event: "push", Ref: "main", SHA: "m1"},
		{Repo: "acme/app", Event: "push", Ref: "dev", SHA: "d1"},
		{Repo: "acme/app", Event: "push", Ref: "gone", SHA: "g1"},
	} {
		if _, err := e.db.CreateRun(ctx, n, "test"); err != nil {
			t.Fatal(err)
		}
	}

	if got := r.once(ctx); got != 1 || wakes != 1 {
		t.Fatalf("queued %d runs, woke %d times", got, wakes)
	}
	queued, _ := e.db.RunsInState(ctx, state.Queued)
	last := queued[len(queued)-1]
	if last.Ref != "main" || last.SHA != "m2" || last.Event != "push" {
		t.Errorf("queued run = %+v", last)
	}
	if got := r.once(ctx); got != 0 {
		t.Errorf("second pass queued %d", got)
	}

	r.heads = func(context.Context, string) (map[string]string, error) { return nil, errors.New("offline") }
	if got := r.once(ctx); got != 0 {
		t.Errorf("queued %d while offline", got)
	}
}
