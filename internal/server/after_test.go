package server

import (
	"context"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/workspace"
)

// endRun queues a run and moves it straight to end, as a worker would.
func endRun(t *testing.T, db *store.DB, n store.NewRun, end state.Run) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := db.CreateRun(ctx, n, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.MoveRun(ctx, id, store.Move{From: state.Queued, To: state.Running, Actor: "w"}); err != nil {
		t.Fatal(err)
	}
	if err := db.MoveRun(ctx, id, store.Move{From: state.Running, To: end, Actor: "w"}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestFollowerQueuesAfterAnotherRepository(t *testing.T) {
	ctx := context.Background()
	src, sha := gitRepo(t, "version: 1\non: { after: [{repo: acme/lib, branches: [main]}] }\njobs:\n  a:\n    steps: [{run: x}]\n")
	e := newIntakeEnv(t)
	e.intake.cfg.Repos["acme/app"].CloneURL = src
	wakes := 0
	f := &follower{cfg: e.intake.cfg, db: e.db, mirrors: workspace.NewMirrors(t.TempDir()), wake: func() { wakes++ }, logger: quiet}
	lib := func(ref string, end state.Run, parent int64) int64 {
		return endRun(t, e.db, store.NewRun{Repo: "acme/lib", Event: "push", Ref: ref, SHA: "abc", Parent: parent}, end)
	}

	lib("main", state.Success, 0) // before the server first looked: not followed
	if got := f.once(ctx); got != 0 {
		t.Fatalf("first look queued %d", got)
	}
	upstream := lib("main", state.Success, 0)
	if got := f.once(ctx); got != 1 {
		t.Fatalf("after a success queued %d", got)
	}
	if got := f.once(ctx); got != 0 {
		t.Fatalf("again queued %d", got)
	}
	lib("main", state.Failed, 0) // status: success only
	lib("dev", state.Success, 0) // branches: [main] only
	lib("main", state.Cancelled, 0)
	if got := f.once(ctx); got != 0 {
		t.Fatalf("non-matching runs queued %d", got)
	}

	queued, _ := e.db.RunsInState(ctx, state.Queued)
	if len(queued) != 1 || wakes != 1 {
		t.Fatalf("queued %+v, woke %d", queued, wakes)
	}
	r := queued[0]
	if r.Repo != "acme/app" || r.Event != pipeline.EventAfter || r.Ref != "main" || r.SHA != sha || r.Parent != upstream {
		t.Errorf("run = %+v", r)
	}
}

func TestFollowerStopsLongChains(t *testing.T) {
	ctx := context.Background()
	src, _ := gitRepo(t, "version: 1\non: { after: [{repo: acme/lib}] }\njobs:\n  a:\n    steps: [{run: x}]\n")
	e := newIntakeEnv(t)
	e.intake.cfg.Repos["acme/app"].CloneURL = src
	f := &follower{cfg: e.intake.cfg, db: e.db, mirrors: workspace.NewMirrors(t.TempDir()), wake: func() {}, logger: quiet}
	level := func(parent int64) int64 {
		return endRun(t, e.db, store.NewRun{Repo: "acme/lib", Event: "after", Ref: "main", SHA: "abc", Parent: parent}, state.Success)
	}
	second := level(level(0))
	f.once(ctx)
	level(second) // the third level: a run after it would be a fourth
	if got := f.once(ctx); got != 0 {
		t.Errorf("a fourth level was queued")
	}
	level(0) // a first level: the run after it is a second
	if got := f.once(ctx); got != 1 {
		t.Errorf("a second level queued %d", got)
	}
}

func TestMatches(t *testing.T) {
	run := store.Run{Repo: "acme/lib", Ref: "release/1", State: state.Failed}
	if !matches(&config.After{Repo: "acme/lib", Branches: []string{"release/*"}, Status: []string{"failed"}}, run) {
		t.Error("release/* failed should match")
	}
	if matches(&config.After{Repo: "acme/lib"}, run) {
		t.Error("a failure matched the default status")
	}
	if matches(&config.After{Repo: "acme/other", Status: []string{"failed"}}, run) {
		t.Error("another repository matched")
	}
}
