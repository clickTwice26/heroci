package server

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"path"
	"slices"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/workspace"
)

// afterEvery is how often the follower looks for finished runs.
const afterEvery = 10 * time.Second

// maxAfterLevels bounds chains of on.after, as GitHub bounds workflow_run
// to three levels: a push's run, a run after it, a run after that, and no
// more. Two repositories that follow each other would otherwise run
// forever.
const maxAfterLevels = 3

// follower queues runs for hero.yml's `on.after`: when a run of another
// repository ends as listed, the repository's default branch runs.
//
// Each repository has a cursor in the database: the last run transition
// considered on its behalf, moved forward in the same transaction that
// queues the run. So a finished run starts at most one run, even across
// crashes, and runs that finished while hero serve was down are still
// seen at the next start. A repository seen for the first time, or a
// hero.yml without on.after, starts from now.
type follower struct {
	cfg     *Config
	db      *store.DB
	mirrors *workspace.Mirrors
	wake    func()
	logger  *slog.Logger
}

func (f *follower) loop(ctx context.Context) {
	ticker := time.NewTicker(afterEvery)
	defer ticker.Stop()
	for {
		f.once(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// once checks every repository and returns how many runs it queued.
func (f *follower) once(ctx context.Context) int {
	queued := 0
	for _, repo := range slices.Sorted(maps.Keys(f.cfg.Repos)) {
		ok, err := f.repo(ctx, repo)
		if err != nil {
			f.logger.Warn("after: could not check", "repo", repo, "err", err)
		}
		if ok {
			queued++
		}
	}
	if queued > 0 {
		f.wake()
	}
	return queued
}

// repo checks one repository and reports whether it queued a run. On an
// error the cursor stays, so the next check looks at the same runs again.
func (f *follower) repo(ctx context.Context, repo string) (bool, error) {
	previous, seen, err := f.db.AfterChecked(ctx, repo)
	if err != nil {
		return false, err
	}
	last, err := f.db.LastTransition(ctx)
	if err != nil || (seen && last == previous) {
		return false, err
	}
	check := store.AfterCheck{Repo: repo, Previous: previous, Seen: seen, Last: last}
	if seen {
		branch, file, err := defaultFile(ctx, f.cfg, f.mirrors, repo)
		if err != nil {
			return false, err
		}
		if file != nil && len(file.On.After) > 0 {
			if check.Run, err = f.match(ctx, repo, branch, file.On.After, previous, last); err != nil {
				return false, err
			}
		}
	}
	id, err := f.db.RecordAfterCheck(ctx, check)
	if err != nil {
		return false, err
	}
	if id != 0 {
		f.logger.Info("after: queued a run", "repo", repo, "run", id, "reason", check.Run.Reason)
	}
	return id != 0, nil
}

// match returns the run to queue for the newest run that finished in
// (after, until] as one of the entries asks, or nil. Several matching runs
// in one check start one run: it builds the branch as it is now anyway.
func (f *follower) match(ctx context.Context, repo, branch string, entries []*config.After, after, until int64) (*store.NewRun, error) {
	var repos []string
	for _, a := range entries {
		if a.Repo != repo {
			repos = append(repos, a.Repo)
		}
	}
	finished, err := f.db.RunsFinished(ctx, after, until, repos)
	if err != nil {
		return nil, err
	}
	for _, done := range slices.Backward(finished) {
		if !slices.ContainsFunc(entries, func(a *config.After) bool { return matches(a, done.Run) }) {
			continue
		}
		depth, err := f.db.Depth(ctx, done.Run.ID, maxAfterLevels)
		if err != nil {
			return nil, err
		}
		if level := depth + 2; level > maxAfterLevels { // the new run's level
			f.logger.Warn("after: not starting a run, the chain is too long", "repo", repo, "after", done.Run.ID, "level", level)
			continue
		}
		sha, err := freshTip(ctx, f.cfg, f.mirrors, repo, branch)
		if err != nil {
			return nil, err
		}
		return &store.NewRun{
			Repo: repo, Event: pipeline.EventAfter, Ref: branch, SHA: sha, Parent: done.Run.ID,
			Reason: fmt.Sprintf("after %s run %d (%s on %s)", done.Run.Repo, done.Run.ID, done.Run.State, done.Run.Ref),
		}, nil
	}
	return nil, nil
}

// matches reports whether run is one entry a waits for.
func matches(a *config.After, run store.Run) bool {
	if a.Repo != run.Repo || !slices.Contains(a.Statuses(), string(run.State)) {
		return false
	}
	if len(a.Branches) == 0 {
		return true
	}
	return slices.ContainsFunc(a.Branches, func(p string) bool {
		ok, err := path.Match(p, run.Ref)
		return err == nil && ok
	})
}
