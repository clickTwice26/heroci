package server

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/clickTwice26/heroci/internal/store"
)

// reconciler finds pushes whose webhook never arrived (GitHub outage, the
// server was down, a network failure) by comparing each repository's
// branch heads with what heroci has built. Only branches heroci has built
// before are checked, so adding a repository does not build every old
// branch at once.
type reconciler struct {
	cfg    *Config
	db     *store.DB
	heads  func(ctx context.Context, cloneURL string) (map[string]string, error)
	wake   func()
	logger *slog.Logger
}

// loop checks every cfg.ReconcileEvery until ctx is done. The first check
// waits one interval, so the inbox is processed first after a restart.
func (r *reconciler) loop(ctx context.Context) {
	ticker := time.NewTicker(time.Duration(r.cfg.ReconcileEvery))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.once(ctx)
		}
	}
}

// once checks every repository and returns how many runs it queued.
func (r *reconciler) once(ctx context.Context) int {
	queued := 0
	for _, repo := range slices.Sorted(maps.Keys(r.cfg.Repos)) {
		n, err := r.repo(ctx, repo)
		if err != nil {
			r.logger.Warn("reconcile: could not check branches", "repo", repo, "err", err)
		}
		queued += n
	}
	if queued > 0 {
		r.wake()
	}
	return queued
}

func (r *reconciler) repo(ctx context.Context, repo string) (int, error) {
	built, err := r.db.BuiltBranches(ctx, repo)
	if err != nil || len(built) == 0 {
		return 0, err
	}
	remote, err := r.heads(ctx, r.cfg.Repos[repo].CloneURL)
	if err != nil {
		return 0, err
	}
	queued := 0
	for _, branch := range slices.Sorted(maps.Keys(built)) {
		head, exists := remote[branch]
		if !exists || head == built[branch] {
			continue
		}
		id, ok, err := r.db.QueueMissedPush(ctx, store.NewRun{Repo: repo, Ref: branch, SHA: head})
		if err != nil {
			return queued, err
		}
		if ok {
			queued++
			r.logger.Warn("reconcile: found a push whose webhook never arrived", "repo", repo, "branch", branch, "sha", head, "run", id)
		}
	}
	return queued, nil
}
