package store

import (
	"context"
	"database/sql"
	"errors"
)

// pushSeen reports whether a push of this commit to this branch already
// has a run, so a push found by both a webhook and the reconciliation
// loop runs once.
func pushSeen(ctx context.Context, tx *sql.Tx, n NewRun) (bool, error) {
	var one int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM runs WHERE repo = ? AND event = 'push' AND ref = ? AND sha = ? LIMIT 1`,
		n.Repo, n.Ref, n.SHA).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// BuiltBranches returns the branches of repo that have had a push run, and
// the commit of the newest one.
func (db *DB) BuiltBranches(ctx context.Context, repo string) (map[string]string, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT ref, sha FROM runs WHERE id IN
		(SELECT max(id) FROM runs WHERE repo = ? AND event = 'push' GROUP BY ref)`, repo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	heads := map[string]string{}
	for rows.Next() {
		var ref, sha string
		if err := rows.Scan(&ref, &sha); err != nil {
			return nil, err
		}
		heads[ref] = sha
	}
	return heads, rows.Err()
}

// QueueMissedPush queues a push run found by the reconciliation loop,
// unless the push already has one. ok is false if it had.
func (db *DB) QueueMissedPush(ctx context.Context, n NewRun) (id int64, ok bool, err error) {
	n.Event = "push"
	err = db.tx(ctx, func(tx *sql.Tx) error {
		seen, err := pushSeen(ctx, tx, n)
		if err != nil || seen {
			return err
		}
		id, err = insertRun(ctx, tx, n, "reconcile")
		ok = err == nil
		return err
	})
	return id, ok, err
}

// LatestFinishedPush returns the newest finished push run of a branch.
func (db *DB) LatestFinishedPush(ctx context.Context, repo, branch string) (Run, error) {
	return scanRun(db.sql.QueryRowContext(ctx, "SELECT "+runColumns+` FROM runs
		WHERE repo = ? AND ref = ? AND event = 'push' AND finished_at > 0 AND state != 'skipped'
		ORDER BY id DESC LIMIT 1`, repo, branch))
}
