package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Deploy states. A deploy is created running (or directly skipped) and
// ends in exactly one final state.
const (
	DeployRunning    = "running"
	DeploySuccess    = "success"
	DeployFailed     = "failed"      // nothing was switched; the old release stays live
	DeployRolledBack = "rolled_back" // the new release went live, failed, and was replaced
	DeploySkipped    = "skipped"     // not started: frozen, paused, condition false, superseded
)

// ErrDeployLocked means another deploy of the same environment is running.
var ErrDeployLocked = errors.New("another deploy of this environment is running")

// Deploy is one deploy to one environment. Times are Unix milliseconds.
type Deploy struct {
	ID         int64  `json:"id"`
	RunID      int64  `json:"run_id"`
	Repo       string `json:"repo"`
	Env        string `json:"env"`
	SHA        string `json:"sha"`
	Release    string `json:"release,omitempty"`
	State      string `json:"state"`
	Step       string `json:"step,omitempty"`
	Error      string `json:"error,omitempty"`
	Config     string `json:"-"` // deploy settings as JSON, for recovery
	CreatedAt  int64  `json:"created_at"`
	FinishedAt int64  `json:"finished_at,omitempty"`
}

// NewDeploy is what is needed to start or skip a deploy.
type NewDeploy struct {
	RunID          int64
	Repo, Env, SHA string
	Config         string // deploy settings as JSON
}

// ReleaseID is the release ID of a deploy: sortable by deploy number.
func ReleaseID(deployID int64, sha string) string {
	return fmt.Sprintf("%08d-%s", deployID, sha[:min(7, len(sha))])
}

const deployColumns = `id, run_id, repo, env, sha, release, state, step, error, config, created_at, finished_at`

func scanDeploy(row interface{ Scan(...any) error }) (Deploy, error) {
	var d Deploy
	err := row.Scan(&d.ID, &d.RunID, &d.Repo, &d.Env, &d.SHA, &d.Release, &d.State, &d.Step, &d.Error, &d.Config, &d.CreatedAt, &d.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// StartDeploy records a running deploy and takes the environment's deploy
// lock. It fails with ErrDeployLocked if another deploy holds it.
func (db *DB) StartDeploy(ctx context.Context, n NewDeploy) (Deploy, error) {
	var d Deploy
	err := db.tx(ctx, func(tx *sql.Tx) error {
		id, err := insertDeploy(ctx, tx, n, DeployRunning, "")
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE deploys SET release = ? WHERE id = ?", ReleaseID(id, n.SHA), id); err != nil {
			return err
		}
		d, err = scanDeploy(tx.QueryRowContext(ctx, "SELECT "+deployColumns+" FROM deploys WHERE id = ?", id))
		return err
	})
	return d, err
}

// SkipDeploy records a deploy that did not start, and why.
func (db *DB) SkipDeploy(ctx context.Context, n NewDeploy, reason string) (int64, error) {
	var id int64
	err := db.tx(ctx, func(tx *sql.Tx) error {
		var err error
		if id, err = insertDeploy(ctx, tx, n, DeploySkipped, reason); err != nil {
			return err
		}
		return addEvent(ctx, tx, EventDeploySkipped, n.RunID, n.Env, reason)
	})
	return id, err
}

func insertDeploy(ctx context.Context, tx *sql.Tx, n NewDeploy, state, reason string) (int64, error) {
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO environments (repo, env) VALUES (?, ?)", n.Repo, n.Env); err != nil {
		return 0, err
	}
	finished := int64(0)
	if state != DeployRunning {
		finished = now()
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO deploys (run_id, repo, env, sha, state, error, config, created_at, finished_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.RunID, n.Repo, n.Env, n.SHA, state, reason, n.Config, now(), finished)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return 0, fmt.Errorf("%s %s: %w", n.Repo, n.Env, ErrDeployLocked)
		}
		return 0, fmt.Errorf("insert deploy: %w", err)
	}
	return res.LastInsertId()
}

// DeployStep writes a step to the journal before the step starts.
func (db *DB) DeployStep(ctx context.Context, id int64, step string) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO deploy_steps (deploy_id, step, at) VALUES (?, ?, ?)", id, step, now()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE deploys SET step = ? WHERE id = ?", step, id)
		return err
	})
}

// DeploySteps returns a deploy's journal, oldest first.
func (db *DB) DeploySteps(ctx context.Context, id int64) ([]string, error) {
	rows, err := db.sql.QueryContext(ctx, "SELECT step FROM deploy_steps WHERE deploy_id = ? ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var steps []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		steps = append(steps, s)
	}
	return steps, rows.Err()
}

// FinishDeploy ends a running deploy, releases the lock, and updates what
// the environment knows is live, in one transaction.
func (db *DB) FinishDeploy(ctx context.Context, id int64, state, reason string) error {
	if state != DeploySuccess && state != DeployFailed && state != DeployRolledBack {
		return fmt.Errorf("deploy %d: %q is not a final state", id, state)
	}
	return db.tx(ctx, func(tx *sql.Tx) error {
		d, err := scanDeploy(tx.QueryRowContext(ctx, "SELECT "+deployColumns+" FROM deploys WHERE id = ?", id))
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "UPDATE deploys SET state = ?, error = ?, finished_at = ? WHERE id = ? AND state = ?",
			state, reason, now(), id, DeployRunning)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return fmt.Errorf("deploy %d is not running: %w", id, ErrConflict)
		}
		if err := updateEnvironment(ctx, tx, d, state); err != nil {
			return err
		}
		return addEvent(ctx, tx, deployEvents[state], d.RunID, d.Env, reason)
	})
}

func updateEnvironment(ctx context.Context, tx *sql.Tx, d Deploy, state string) error {
	var err error
	switch state {
	case DeploySuccess:
		_, err = tx.ExecContext(ctx, `UPDATE environments SET current_release = ?, last_good_release = ?,
			last_good_sha = ?, failures_in_row = 0 WHERE repo = ? AND env = ?`, d.Release, d.Release, d.SHA, d.Repo, d.Env)
	case DeployRolledBack:
		_, err = tx.ExecContext(ctx, `UPDATE environments SET current_release = last_good_release,
			failures_in_row = failures_in_row + 1 WHERE repo = ? AND env = ?`, d.Repo, d.Env)
	case DeployFailed:
		// Usually nothing was switched. But if the release went live and
		// could not be rolled back, it is what users see now.
		_, err = tx.ExecContext(ctx, `UPDATE environments SET failures_in_row = failures_in_row + 1,
			current_release = CASE WHEN EXISTS (SELECT 1 FROM deploy_steps WHERE deploy_id = ? AND step = 'activate')
				THEN ? ELSE current_release END
			WHERE repo = ? AND env = ?`, d.ID, d.Release, d.Repo, d.Env)
	}
	return err
}

// Deploy returns one deploy.
func (db *DB) Deploy(ctx context.Context, id int64) (Deploy, error) {
	return scanDeploy(db.sql.QueryRowContext(ctx, "SELECT "+deployColumns+" FROM deploys WHERE id = ?", id))
}

// DeployFilter selects deploys for ListDeploys. Zero values match all.
type DeployFilter struct {
	Repo, Env, State string
	Limit            int // default 20, at most 500
}

// ListDeploys returns the newest deploys matching f, newest first.
func (db *DB) ListDeploys(ctx context.Context, f DeployFilter) ([]Deploy, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 20
	}
	rows, err := db.sql.QueryContext(ctx, "SELECT "+deployColumns+` FROM deploys
		WHERE (? = '' OR repo = ?) AND (? = '' OR env = ?) AND (? = '' OR state = ?)
		ORDER BY id DESC LIMIT ?`, f.Repo, f.Repo, f.Env, f.Env, f.State, f.State, min(limit, 500))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	deploys := []Deploy{}
	for rows.Next() {
		d, err := scanDeploy(rows)
		if err != nil {
			return nil, err
		}
		deploys = append(deploys, d)
	}
	return deploys, rows.Err()
}
