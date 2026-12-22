package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/clickTwice26/heroci/internal/state"
)

// Event kinds: what `notify:` in server.yml can ask to hear about.
const (
	EventRunFailed        = "run_failed"
	EventRunRecovered     = "run_recovered" // passed, after the previous run of the same ref failed
	EventDeploySucceeded  = "deploy_succeeded"
	EventDeployFailed     = "deploy_failed"
	EventDeployRolledBack = "deploy_rolled_back"
	EventDeploySkipped    = "deploy_skipped" // frozen, paused after failures, or superseded
	EventApprovalWaiting  = "approval_waiting"
)

// EventKinds lists every kind.
func EventKinds() []string {
	return []string{EventRunFailed, EventRunRecovered, EventDeploySucceeded, EventDeployFailed,
		EventDeployRolledBack, EventDeploySkipped, EventApprovalWaiting}
}

// Event is something people may want to hear about. At is Unix milliseconds.
type Event struct {
	ID     int64
	Kind   string
	Env    string // deploys and approvals only
	Detail string // why
	At     int64
	Run    Run
}

// addEvent records an event. Called in the transaction that makes it true.
func addEvent(ctx context.Context, tx *sql.Tx, kind string, runID int64, env, detail string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO events (kind, run_id, env, detail, created_at) VALUES (?, ?, ?, ?, ?)",
		kind, runID, env, detail, now())
	if err != nil {
		return fmt.Errorf("record event %s of run %d: %w", kind, runID, err)
	}
	return nil
}

// addRunEvent records the event of a run that just reached a final state.
func addRunEvent(ctx context.Context, tx *sql.Tx, runID int64, m Move) error {
	switch m.To {
	case state.Failed:
		// A failed deploy fails its run too: one event is enough.
		told, err := exists(ctx, tx, "SELECT 1 FROM events WHERE run_id = ? AND kind IN (?, ?)",
			runID, EventDeployFailed, EventDeployRolledBack)
		if err != nil || told {
			return err
		}
		return addEvent(ctx, tx, EventRunFailed, runID, "", m.Reason)
	case state.Success:
		var previous state.Run
		err := tx.QueryRowContext(ctx, `SELECT p.state FROM runs p JOIN runs r ON r.id = ?
			WHERE p.repo = r.repo AND p.event = r.event AND p.ref = r.ref AND p.pr = r.pr AND p.id < r.id
			AND p.state IN (?, ?) ORDER BY p.id DESC LIMIT 1`, runID, state.Success, state.Failed).Scan(&previous)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && previous == state.Success) {
			return nil
		}
		if err != nil {
			return err
		}
		return addEvent(ctx, tx, EventRunRecovered, runID, "", "")
	}
	return nil
}

func exists(ctx context.Context, tx *sql.Tx, query string, args ...any) (bool, error) {
	var one int
	err := tx.QueryRowContext(ctx, query+" LIMIT 1", args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// deployEvents is the event of each way a deploy can end.
var deployEvents = map[string]string{
	DeploySuccess:    EventDeploySucceeded,
	DeployFailed:     EventDeployFailed,
	DeployRolledBack: EventDeployRolledBack,
}
