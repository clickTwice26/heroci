package report

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"path/filepath"
	"strconv"
	"time"

	"github.com/clickTwice26/heroci/internal/github"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/worker"
)

// Retry policy for temporary failures.
const (
	pollEvery    = 2 * time.Second
	firstBackoff = 5 * time.Second
	maxBackoff   = 30 * time.Minute
	giveUpAfter  = 24 * time.Hour
	batch        = 20
)

// Reporter delivers the outbox to GitHub.
type Reporter struct {
	DB      *store.DB
	API     *github.API            // nil: reporting is off and reports are dropped
	Enabled func(repo string) bool // whether a repository's runs are reported; nil: all
	LogDir  string                 // run logs, for failure details
	WorkDir string                 // run checkouts, to make annotation paths relative
	Logger  *slog.Logger

	now func() time.Time // tests replace it
}

// Loop delivers due reports until ctx is done.
func (r *Reporter) Loop(ctx context.Context) {
	ticker := time.NewTicker(pollEvery)
	defer ticker.Stop()
	for {
		r.DeliverDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// DeliverDue delivers every report that is due now.
func (r *Reporter) DeliverDue(ctx context.Context) {
	for ctx.Err() == nil {
		due, err := r.DB.DueReports(ctx, batch)
		if err != nil {
			r.Logger.Error("read the GitHub outbox", "err", err)
			return
		}
		for _, rep := range due {
			r.deliverOne(ctx, rep)
		}
		if len(due) < batch {
			return
		}
	}
}

func (r *Reporter) deliverOne(ctx context.Context, rep store.Report) {
	err := r.send(ctx, rep)
	if err == nil {
		if err := r.DB.ReportDone(ctx, rep); err != nil {
			r.Logger.Error("mark GitHub report done", "run", rep.RunID, "err", err)
		}
		return
	}
	clock := time.Now
	if r.now != nil {
		clock = r.now
	}
	retryAt := retryAt(rep, err, clock())
	if retryAt == 0 {
		r.Logger.Error("GitHub report given up", "run", rep.RunID, "attempts", rep.Attempts+1, "err", err)
	} else {
		r.Logger.Warn("GitHub report failed, will retry", "run", rep.RunID, "attempts", rep.Attempts+1, "err", err)
	}
	if err := r.DB.ReportFailed(ctx, rep, retryAt, err.Error()); err != nil {
		r.Logger.Error("record GitHub report failure", "run", rep.RunID, "err", err)
	}
}

// send creates or updates the check run that shows the run's current state.
func (r *Reporter) send(ctx context.Context, rep store.Report) error {
	run, err := r.DB.Run(ctx, rep.RunID)
	if err != nil {
		return err
	}
	if r.API == nil || (r.Enabled != nil && !r.Enabled(run.Repo)) {
		return nil // nothing to tell: done
	}
	logPath := ""
	if run.Attempt > 0 {
		logPath = worker.LogPath(r.LogDir, run.ID, run.Attempt)
	}
	check := checkFor(run, logPath, filepath.Join(r.WorkDir, strconv.FormatInt(run.ID, 10)))

	id, exists, err := r.DB.CheckID(ctx, run.ID)
	if err != nil {
		return err
	}
	if exists {
		return r.API.UpdateCheck(ctx, run.Repo, id, check)
	}
	id, err = r.API.CreateCheck(ctx, run.Repo, check)
	if err != nil {
		return err
	}
	return r.DB.SetCheckID(ctx, run.ID, id)
}

// retryAt returns when to try again, or 0 to give up: on a permanent
// error, or when the report is a day old.
func retryAt(rep store.Report, err error, now time.Time) int64 {
	if !github.Temporary(err) || now.Sub(time.UnixMilli(rep.Created)) > giveUpAfter {
		return 0
	}
	wait := min(firstBackoff<<min(rep.Attempts, 20), maxBackoff)
	wait += rand.N(wait / 5) //nolint:gosec // jitter, not security: failed reports do not all retry at once
	return now.Add(wait).UnixMilli()
}
