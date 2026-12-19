package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/clickTwice26/heroci/internal/state"
)

// AfterChecked returns the last run transition the server considered for
// repo's on.after, and false if it never looked.
func (db *DB) AfterChecked(ctx context.Context, repo string) (int64, bool, error) {
	var last int64
	err := db.sql.QueryRowContext(ctx, `SELECT last_transition FROM after_checks WHERE repo = ?`, repo).Scan(&last)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return last, err == nil, err
}

// LastTransition returns the newest run transition's id, 0 if none.
func (db *DB) LastTransition(ctx context.Context) (int64, error) {
	var last sql.NullInt64
	err := db.sql.QueryRowContext(ctx, `SELECT max(id) FROM run_transitions`).Scan(&last)
	return last.Int64, err
}

// FinishedRun is a run that ended in success or failure, and the
// transition that ended it.
type FinishedRun struct {
	Transition int64
	Run        Run
}

// RunsFinished returns the runs of repos that ended in success or failure
// with a transition in (after, until], oldest first.
func (db *DB) RunsFinished(ctx context.Context, after, until int64, repos []string) ([]FinishedRun, error) {
	if len(repos) == 0 {
		return nil, nil
	}
	args := []any{after, until, state.Success, state.Failed}
	for _, r := range repos {
		args = append(args, r)
	}
	// Only placeholders are joined into the query; the values stay in args.
	query := `SELECT t.id, t.run_id FROM run_transitions t JOIN runs r ON r.id = t.run_id ` + //nolint:gosec // see above
		`WHERE t.id > ? AND t.id <= ? AND t.to_state IN (?, ?) AND r.repo IN (?` + strings.Repeat(", ?", len(repos)-1) + `) ORDER BY t.id`
	rows, err := db.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list finished runs: %w", err)
	}
	type found struct{ transition, run int64 }
	var ids []found
	for rows.Next() {
		var f found
		if err := rows.Scan(&f.transition, &f.run); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, f)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	out := make([]FinishedRun, 0, len(ids))
	for _, f := range ids {
		run, err := db.Run(ctx, f.run)
		if err != nil {
			return nil, err
		}
		out = append(out, FinishedRun{Transition: f.transition, Run: run})
	}
	return out, nil
}

// Depth returns how many runs started one another before run id: 0 for a
// run nobody started through on.after. It stops counting at limit.
func (db *DB) Depth(ctx context.Context, id int64, limit int) (int, error) {
	depth := 0
	for depth < limit {
		var parent int64
		err := db.sql.QueryRowContext(ctx, `SELECT parent_run FROM runs WHERE id = ?`, id).Scan(&parent)
		if err != nil {
			return depth, err
		}
		if parent == 0 {
			break
		}
		depth, id = depth+1, parent
	}
	return depth, nil
}

// AfterCheck is one look at finished runs on behalf of Repo.
type AfterCheck struct {
	Repo     string
	Previous int64 // what AfterChecked returned
	Seen     bool  // whether AfterChecked found a row
	Last     int64 // the last transition considered now
	Run      *NewRun
}

// RecordAfterCheck moves repo's cursor from c.Previous to c.Last and
// queues c.Run, in one transaction: a finished run starts at most one run,
// even across a crash. It returns the new run's ID (0 if none), or
// ErrConflict if the cursor is no longer c.Previous.
func (db *DB) RecordAfterCheck(ctx context.Context, c AfterCheck) (int64, error) {
	var id int64
	err := db.tx(ctx, func(tx *sql.Tx) error {
		var res sql.Result
		var err error
		if !c.Seen {
			res, err = tx.ExecContext(ctx, `INSERT INTO after_checks (repo, last_transition) VALUES (?, ?) ON CONFLICT DO NOTHING`, c.Repo, c.Last)
		} else {
			res, err = tx.ExecContext(ctx, `UPDATE after_checks SET last_transition = ? WHERE repo = ? AND last_transition = ?`, c.Last, c.Repo, c.Previous)
		}
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrConflict
		}
		if c.Run != nil {
			id, err = insertRun(ctx, tx, *c.Run, "after")
		}
		return err
	})
	return id, err
}
