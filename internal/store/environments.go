package store

import (
	"context"
	"database/sql"
	"errors"
)

// Environment is what is live in one environment of a repository, and the
// controls that protect it.
type Environment struct {
	Repo            string `json:"repo"`
	Env             string `json:"env"`
	CurrentRelease  string `json:"current_release,omitempty"`
	LastGoodRelease string `json:"last_good_release,omitempty"`
	LastGoodSHA     string `json:"last_good_sha,omitempty"`
	Frozen          bool   `json:"frozen"`
	FrozenReason    string `json:"frozen_reason,omitempty"`
	FailuresInRow   int    `json:"failures_in_row"`
}

const environmentColumns = `repo, env, current_release, last_good_release, last_good_sha, frozen, frozen_reason, failures_in_row`

func scanEnvironment(row interface{ Scan(...any) error }) (Environment, error) {
	var e Environment
	err := row.Scan(&e.Repo, &e.Env, &e.CurrentRelease, &e.LastGoodRelease, &e.LastGoodSHA, &e.Frozen, &e.FrozenReason, &e.FailuresInRow)
	return e, err
}

// Environment returns an environment. One never deployed to is returned
// empty, not as an error.
func (db *DB) Environment(ctx context.Context, repo, env string) (Environment, error) {
	e, err := scanEnvironment(db.sql.QueryRowContext(ctx,
		"SELECT "+environmentColumns+" FROM environments WHERE repo = ? AND env = ?", repo, env))
	if errors.Is(err, sql.ErrNoRows) {
		return Environment{Repo: repo, Env: env}, nil
	}
	return e, err
}

// Environments returns every environment ever deployed to or frozen.
func (db *DB) Environments(ctx context.Context) ([]Environment, error) {
	rows, err := db.sql.QueryContext(ctx, "SELECT "+environmentColumns+" FROM environments ORDER BY repo, env")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	envs := []Environment{}
	for rows.Next() {
		e, err := scanEnvironment(rows)
		if err != nil {
			return nil, err
		}
		envs = append(envs, e)
	}
	return envs, rows.Err()
}

// Freeze stops all deploys to an environment until Unfreeze.
func (db *DB) Freeze(ctx context.Context, repo, env, reason string) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO environments (repo, env, frozen, frozen_reason) VALUES (?, ?, 1, ?)
			ON CONFLICT (repo, env) DO UPDATE SET frozen = 1, frozen_reason = excluded.frozen_reason`, repo, env, reason)
		return err
	})
}

// Unfreeze allows deploys again. It also resets the failure count, which
// resumes automatic deploys paused by the circuit breaker.
func (db *DB) Unfreeze(ctx context.Context, repo, env string) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE environments SET frozen = 0, frozen_reason = '', failures_in_row = 0
			WHERE repo = ? AND env = ?`, repo, env)
		return err
	})
}
