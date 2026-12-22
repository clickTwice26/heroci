package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Approval states. Only pending moves, and only once.
const (
	ApprovalPending   = "pending"
	ApprovalApproved  = "approved"
	ApprovalRejected  = "rejected"
	ApprovalExpired   = "expired"   // nobody decided in time
	ApprovalCancelled = "cancelled" // the run stopped while it waited
)

// Approval is a request for a person's decision before one deploy.
// Times are Unix milliseconds.
type Approval struct {
	ID          int64  `json:"id"`
	RunID       int64  `json:"run_id"`
	Repo        string `json:"repo"`
	Env         string `json:"env"`
	SHA         string `json:"sha"`
	State       string `json:"state"`
	RequestedAt int64  `json:"requested_at"`
	DecidedAt   int64  `json:"decided_at,omitempty"`
	DecidedBy   string `json:"decided_by,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

const approvalColumns = `id, run_id, repo, env, sha, state, requested_at, decided_at, decided_by, reason`

func scanApproval(row interface{ Scan(...any) error }) (Approval, error) {
	var a Approval
	err := row.Scan(&a.ID, &a.RunID, &a.Repo, &a.Env, &a.SHA, &a.State, &a.RequestedAt, &a.DecidedAt, &a.DecidedBy, &a.Reason)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

// RequestApproval returns the approval for a run's deploy to env, creating
// it as pending if there is none. An existing one is returned as it is,
// decided or not, so a retried run keeps the decision.
func (db *DB) RequestApproval(ctx context.Context, runID int64, repo, env, sha string) (Approval, error) {
	var a Approval
	err := db.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO approvals (run_id, repo, env, sha, state, requested_at)
			VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (run_id, env) DO NOTHING`,
			runID, repo, env, sha, ApprovalPending, now())
		if err != nil {
			return fmt.Errorf("request approval: %w", err)
		}
		// Only a new request is news, not a retried run finding its old one.
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n > 0 {
			if err := addEvent(ctx, tx, EventApprovalWaiting, runID, env, ""); err != nil {
				return err
			}
		}
		a, err = scanApproval(tx.QueryRowContext(ctx, "SELECT "+approvalColumns+" FROM approvals WHERE run_id = ? AND env = ?", runID, env))
		return err
	})
	return a, err
}

// Approval returns one approval.
func (db *DB) Approval(ctx context.Context, id int64) (Approval, error) {
	return scanApproval(db.sql.QueryRowContext(ctx, "SELECT "+approvalColumns+" FROM approvals WHERE id = ?", id))
}

// RunApprovals returns the approvals of a run, oldest first.
func (db *DB) RunApprovals(ctx context.Context, runID int64) ([]Approval, error) {
	return db.queryApprovals(ctx, "SELECT "+approvalColumns+" FROM approvals WHERE run_id = ? ORDER BY id", runID)
}

// PendingApprovals returns every approval still waiting, oldest first.
func (db *DB) PendingApprovals(ctx context.Context) ([]Approval, error) {
	return db.queryApprovals(ctx, "SELECT "+approvalColumns+" FROM approvals WHERE state = ? ORDER BY id", ApprovalPending)
}

func (db *DB) queryApprovals(ctx context.Context, query string, args ...any) ([]Approval, error) {
	rows, err := db.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Approval
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

// DecideApproval moves a pending approval to state, recording who and
// why. It returns ErrConflict if the approval is no longer pending.
func (db *DB) DecideApproval(ctx context.Context, id int64, state, by, reason string) (Approval, error) {
	if state == ApprovalPending {
		return Approval{}, fmt.Errorf("an approval cannot go back to pending")
	}
	var a Approval
	err := db.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE approvals SET state = ?, decided_at = ?, decided_by = ?, reason = ?
			WHERE id = ? AND state = ?`, state, now(), by, reason, id, ApprovalPending)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			if _, err := scanApproval(tx.QueryRowContext(ctx, "SELECT "+approvalColumns+" FROM approvals WHERE id = ?", id)); errors.Is(err, ErrNotFound) {
				return ErrNotFound
			}
			return ErrConflict
		}
		a, err = scanApproval(tx.QueryRowContext(ctx, "SELECT "+approvalColumns+" FROM approvals WHERE id = ?", id))
		return err
	})
	return a, err
}
