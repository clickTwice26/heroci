package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ScheduleChecked returns when the scheduler last checked repo's
// on.schedule, and false if it never did.
func (db *DB) ScheduleChecked(ctx context.Context, repo string) (time.Time, bool, error) {
	var ms int64
	err := db.sql.QueryRowContext(ctx, `SELECT checked_at FROM schedule_checks WHERE repo = ?`, repo).Scan(&ms)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return time.UnixMilli(ms), true, nil
}

// ScheduleCheck is one check of a repository's schedules.
type ScheduleCheck struct {
	Repo     string
	Previous time.Time // what ScheduleChecked returned; zero if never
	At       time.Time // this check
	Run      *NewRun   // the run to queue, or nil if no schedule fired
}

// RecordScheduleCheck moves repo's check time from c.Previous to c.At and
// queues c.Run, in one transaction. So a schedule time is run exactly
// once, even across a crash. It returns the new run's ID (0 if none), or
// ErrConflict if the check time is no longer c.Previous.
func (db *DB) RecordScheduleCheck(ctx context.Context, c ScheduleCheck) (int64, error) {
	var id int64
	err := db.tx(ctx, func(tx *sql.Tx) error {
		var res sql.Result
		var err error
		if c.Previous.IsZero() {
			res, err = tx.ExecContext(ctx, `INSERT INTO schedule_checks (repo, checked_at) VALUES (?, ?) ON CONFLICT DO NOTHING`,
				c.Repo, c.At.UnixMilli())
		} else {
			res, err = tx.ExecContext(ctx, `UPDATE schedule_checks SET checked_at = ? WHERE repo = ? AND checked_at = ?`,
				c.At.UnixMilli(), c.Repo, c.Previous.UnixMilli())
		}
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrConflict
		}
		if c.Run != nil {
			id, err = insertRun(ctx, tx, *c.Run, "scheduler")
		}
		return err
	})
	return id, err
}
