package server

import (
	"context"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/workspace"
)

func TestSchedulerQueuesOncePerFiring(t *testing.T) {
	ctx := context.Background()
	src, sha := gitRepo(t, "version: 1\non: { schedule: ['0 3 * * *'] }\njobs:\n  a:\n    steps: [{run: x}]\n")
	e := newIntakeEnv(t)
	e.intake.cfg.Repos["acme/app"].CloneURL = src

	clock := time.Date(2026, 12, 16, 2, 0, 0, 0, time.UTC)
	wakes := 0
	s := &scheduler{
		cfg: e.intake.cfg, db: e.db, mirrors: workspace.NewMirrors(t.TempDir()),
		wake: func() { wakes++ }, logger: quiet, now: func() time.Time { return clock },
	}

	steps := []struct {
		at   string
		want int
	}{
		{"02:00", 0}, // first sight: starts the clock
		{"02:59", 0},
		{"03:00", 1}, // fires
		{"03:00", 0}, // same minute, already run
		{"03:30", 0},
	}
	for _, step := range steps {
		clock, _ = time.Parse("2006-01-02 15:04", "2026-12-16 "+step.at)
		if got := s.once(ctx); got != step.want {
			t.Fatalf("at %s queued %d, want %d", step.at, got, step.want)
		}
	}

	// Down for two days: the missed firings run once, not twice.
	clock = clock.Add(48 * time.Hour)
	if got := s.once(ctx); got != 1 {
		t.Errorf("after an outage queued %d, want 1", got)
	}

	queued, _ := e.db.RunsInState(ctx, state.Queued)
	if len(queued) != 2 || wakes != 2 {
		t.Fatalf("queued %d runs, woke %d times", len(queued), wakes)
	}
	if r := queued[0]; r.Event != pipeline.EventSchedule || r.Ref != "main" || r.SHA != sha {
		t.Errorf("run = %+v", r)
	}
}

func TestSchedulerIgnoresRepoWithoutSchedule(t *testing.T) {
	ctx := context.Background()
	src, _ := gitRepo(t, "version: 1\njobs:\n  a:\n    steps: [{run: x}]\n")
	e := newIntakeEnv(t)
	e.intake.cfg.Repos["acme/app"].CloneURL = src
	clock := time.Date(2026, 12, 16, 2, 0, 0, 0, time.UTC)
	s := &scheduler{cfg: e.intake.cfg, db: e.db, mirrors: workspace.NewMirrors(t.TempDir()),
		wake: func() {}, logger: quiet, now: func() time.Time { return clock }}
	for range 3 {
		if got := s.once(ctx); got != 0 {
			t.Fatalf("queued %d", got)
		}
		clock = clock.Add(24 * time.Hour)
	}
}
