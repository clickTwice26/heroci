package server

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/cron"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/workspace"
)

// scheduleEvery is how often the scheduler looks at the clock. Schedules
// have one-minute resolution; checking twice a minute keeps a run at most
// half a minute late.
const scheduleEvery = 30 * time.Second

// scheduler queues runs for hero.yml's `on.schedule`, on each repository's
// default branch. It reads hero.yml from the mirror without fetching, and
// fetches only when a schedule fires, so idle repositories cost nothing.
//
// Each repository's last check time is in the database, moved forward in
// the same transaction that queues the run: a schedule time is run once,
// even across crashes. Times missed while hero serve was down are run
// once at the next start (looking back a week at most), not once each.
type scheduler struct {
	cfg     *Config
	db      *store.DB
	mirrors *workspace.Mirrors
	wake    func()
	logger  *slog.Logger
	now     func() time.Time
}

func (s *scheduler) loop(ctx context.Context) {
	ticker := time.NewTicker(scheduleEvery)
	defer ticker.Stop()
	for {
		s.once(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// once checks every repository and returns how many runs it queued.
func (s *scheduler) once(ctx context.Context) int {
	queued := 0
	for _, repo := range slices.Sorted(maps.Keys(s.cfg.Repos)) {
		ok, err := s.repo(ctx, repo)
		if err != nil {
			s.logger.Warn("schedule: could not check", "repo", repo, "err", err)
		}
		if ok {
			queued++
		}
	}
	if queued > 0 {
		s.wake()
	}
	return queued
}

// repo checks one repository and reports whether it queued a run. On an
// error nothing is recorded, so the next check tries the same times again.
func (s *scheduler) repo(ctx context.Context, repo string) (bool, error) {
	now := s.now()
	previous, seen, err := s.db.ScheduleChecked(ctx, repo)
	if err != nil {
		return false, err
	}
	check := store.ScheduleCheck{Repo: repo, Previous: previous, At: now}
	if !seen { // a new repository starts now; nothing before counts
		_, err := s.db.RecordScheduleCheck(ctx, check)
		return false, err
	}

	branch, fired, err := s.fired(ctx, repo, previous, now)
	if err != nil {
		return false, err
	}
	if fired != "" {
		run, err := s.newRun(ctx, repo, branch, fired)
		if err != nil {
			return false, err
		}
		check.Run = &run
	}
	id, err := s.db.RecordScheduleCheck(ctx, check)
	if err != nil {
		return false, err
	}
	if id != 0 {
		s.logger.Info("schedule: queued a run", "repo", repo, "run", id, "reason", check.Run.Reason)
	}
	return id != 0, nil
}

// fired returns the default branch and a description of the schedule that
// fired in (after, until], or "" if none did.
func (s *scheduler) fired(ctx context.Context, repo string, after, until time.Time) (branch, fired string, err error) {
	branch, f, err := defaultFile(ctx, s.cfg, s.mirrors, repo)
	if err != nil || f == nil {
		return branch, "", err
	}
	for _, expr := range f.On.Schedule {
		sched, err := cron.Parse(expr)
		if err != nil {
			continue
		}
		if at, ok := sched.FiredBetween(after, until); ok {
			return branch, fmt.Sprintf("on.schedule %q at %s UTC", expr, at.Format("2006-01-02 15:04")), nil
		}
	}
	return branch, "", nil
}

// newRun fetches the repository, so the run builds the branch as it is now.
func (s *scheduler) newRun(ctx context.Context, repo, branch, reason string) (store.NewRun, error) {
	sha, err := freshTip(ctx, s.cfg, s.mirrors, repo, branch)
	if err != nil {
		return store.NewRun{}, err
	}
	return store.NewRun{Repo: repo, Event: pipeline.EventSchedule, Ref: branch, SHA: sha, Reason: reason}, nil
}

// defaultFile reads hero.yml on repo's default branch from the mirror,
// without fetching (the mirror is cloned the first time). f is nil when
// the branch has no hero.yml, or a broken one: that shows up in push
// runs, not here.
func defaultFile(ctx context.Context, cfg *Config, mirrors *workspace.Mirrors, repo string) (branch string, f *config.File, err error) {
	if !mirrors.Has(repo) {
		url, _ := cfg.CloneURL(repo)
		if err := mirrors.Sync(ctx, repo, url); err != nil {
			return "", nil, err
		}
	}
	branch, err = mirrors.DefaultBranch(ctx, repo)
	if err != nil {
		return "", nil, err
	}
	sha, err := mirrors.Resolve(ctx, repo, branch)
	if err != nil {
		return "", nil, err
	}
	data, err := mirrors.ReadFile(ctx, repo, sha, config.FileName)
	if err != nil {
		return branch, nil, nil
	}
	f, err = config.Parse(data)
	if err != nil {
		return branch, nil, nil
	}
	return branch, f, nil
}

// freshTip fetches repo and returns the commit branch points to now.
func freshTip(ctx context.Context, cfg *Config, mirrors *workspace.Mirrors, repo, branch string) (string, error) {
	url, _ := cfg.CloneURL(repo)
	if err := mirrors.Sync(ctx, repo, url); err != nil {
		return "", err
	}
	return mirrors.Resolve(ctx, repo, branch)
}
