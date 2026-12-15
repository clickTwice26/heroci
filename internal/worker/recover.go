package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"

	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

// Recovery says what Recover found and did.
type Recovery struct {
	Interrupted int `json:"interrupted"` // runs that were going when heroci stopped
	Requeued    int `json:"requeued"`    // will run again
	GaveUp      int `json:"gave_up"`     // used up their attempts and failed
	Worktrees   int `json:"worktrees"`   // leftover worktrees removed
}

// Recover brings the state back to a correct place after heroci stopped,
// for any reason, including kill -9 and power loss. It must run before any
// worker starts. It is safe to run more than once, and to crash halfway:
// every step is a single atomic state move.
func Recover(ctx context.Context, d Deps, maxAttempts int, logger *slog.Logger) (Recovery, error) {
	var r Recovery

	running, err := d.DB.RunsInState(ctx, state.Running)
	if err != nil {
		return r, err
	}
	for _, run := range running {
		err := move(ctx, d.DB, run.ID, state.Running, state.Interrupted, "heroci stopped while the run was in progress")
		if err != nil {
			return r, err
		}
		r.Interrupted++
	}

	interrupted, err := d.DB.RunsInState(ctx, state.Interrupted)
	if err != nil {
		return r, err
	}
	for _, run := range interrupted {
		if run.Attempt < maxAttempts {
			err = move(ctx, d.DB, run.ID, state.Interrupted, state.Queued, "retrying after interruption")
			r.Requeued++
		} else {
			err = move(ctx, d.DB, run.ID, state.Interrupted, state.Failed,
				fmt.Sprintf("interrupted on all %d attempts; giving up", run.Attempt))
			r.GaveUp++
		}
		if err != nil {
			return r, err
		}
	}

	r.Worktrees = d.removeLeftoverWorktrees(ctx, logger)
	logger.Info("recovery finished", "interrupted", r.Interrupted, "requeued", r.Requeued, "gave_up", r.GaveUp, "worktrees", r.Worktrees)
	return r, nil
}

// move changes state as the "recovery" actor. A conflict means another
// recovery already moved it, which is fine.
func move(ctx context.Context, db *store.DB, id int64, from, to state.Run, reason string) error {
	err := db.MoveRun(ctx, id, store.Move{From: from, To: to, Actor: "recovery", Reason: reason})
	if errors.Is(err, store.ErrConflict) {
		return nil
	}
	return err
}

// removeLeftoverWorktrees deletes worktrees of runs that are no longer
// running. No worker runs yet, so none of them is in use.
func (d Deps) removeLeftoverWorktrees(ctx context.Context, logger *slog.Logger) int {
	entries, err := os.ReadDir(d.WorkDir)
	if err != nil {
		return 0 // no work directory yet
	}
	removed := 0
	for _, e := range entries {
		id, err := strconv.ParseInt(e.Name(), 10, 64)
		if err != nil {
			logger.Warn("unexpected entry in work directory; leaving it", "name", e.Name())
			continue
		}
		run, err := d.DB.Run(ctx, id)
		if err != nil {
			logger.Warn("worktree of unknown run; leaving it", "run", id, "err", err)
			continue
		}
		if err := d.Mirrors.Remove(ctx, run.Repo, filepath.Join(d.WorkDir, e.Name())); err != nil {
			logger.Warn("could not remove leftover worktree", "run", id, "err", err)
			continue
		}
		removed++
	}
	return removed
}
