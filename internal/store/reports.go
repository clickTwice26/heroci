package store

import (
	"context"
	"database/sql"
	"errors"
)

// Report is a pending "tell GitHub about this run" from the outbox.
type Report struct {
	ID       int64
	RunID    int64
	Version  int64 // pass back to ReportDone
	Attempts int   // failed deliveries so far
	Created  int64 // Unix milliseconds
}

// enqueueReport records that a run's state must be reported. Called in the
// transaction that changes the state. A report that already failed keeps
// its backoff; a fresh one is due at once.
func enqueueReport(ctx context.Context, tx *sql.Tx, runID, at int64) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO reports (run_id, next_at, created_at) VALUES (?, ?, ?)
		ON CONFLICT (run_id) WHERE done_at = 0 DO UPDATE SET
			version = version + 1,
			next_at = CASE WHEN attempts = 0 THEN excluded.next_at ELSE next_at END`,
		runID, at, at)
	return err
}

// DueReports returns up to limit pending reports that are due, oldest first.
func (db *DB) DueReports(ctx context.Context, limit int) ([]Report, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT id, run_id, version, attempts, created_at FROM reports
		WHERE done_at = 0 AND next_at <= ? ORDER BY next_at, id LIMIT ?`, now(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var reports []Report
	for rows.Next() {
		var r Report
		if err := rows.Scan(&r.ID, &r.RunID, &r.Version, &r.Attempts, &r.Created); err != nil {
			return nil, err
		}
		reports = append(reports, r)
	}
	return reports, rows.Err()
}

// ReportDone marks a report delivered. If the run changed while it was
// being delivered (the version moved on), the report stays pending and is
// due at once, so the newer state is sent too.
func (db *DB) ReportDone(ctx context.Context, r Report) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		t := now()
		res, err := tx.ExecContext(ctx, "UPDATE reports SET done_at = ?, error = '' WHERE id = ? AND version = ?", t, r.ID, r.Version)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n > 0 {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE reports SET attempts = 0, next_at = ?, error = '' WHERE id = ?", t, r.ID)
		return err
	})
}

// ReportFailed records a failed delivery. With retryAt 0 the report is
// given up (its error stays for `hero` to show); otherwise it is retried
// then.
func (db *DB) ReportFailed(ctx context.Context, r Report, retryAt int64, reason string) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		if retryAt == 0 {
			_, err := tx.ExecContext(ctx, "UPDATE reports SET done_at = ?, attempts = attempts + 1, error = ? WHERE id = ?", now(), "gave up: "+reason, r.ID)
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE reports SET attempts = attempts + 1, next_at = ?, error = ? WHERE id = ?", retryAt, reason, r.ID)
		return err
	})
}

// CheckID returns the GitHub check run of a run; ok is false if none has
// been created yet.
func (db *DB) CheckID(ctx context.Context, runID int64) (id int64, ok bool, err error) {
	err = db.sql.QueryRowContext(ctx, "SELECT check_id FROM github_checks WHERE run_id = ?", runID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

// SetCheckID records the GitHub check run created for a run.
func (db *DB) SetCheckID(ctx context.Context, runID, checkID int64) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO github_checks (run_id, check_id) VALUES (?, ?)", runID, checkID)
		return err
	})
}
