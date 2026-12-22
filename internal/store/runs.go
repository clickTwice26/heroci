package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/clickTwice26/heroci/internal/state"
)

// Errors callers may check with errors.Is.
var (
	ErrNotFound = errors.New("not found")
	// ErrConflict: the run was not in the expected state any more; someone
	// else moved it first. The caller should re-read and decide again.
	ErrConflict = errors.New("state changed concurrently")
)

// Run is one pipeline execution for one commit. Times are Unix milliseconds.
type Run struct {
	ID         int64     `json:"id"`
	Repo       string    `json:"repo"`
	Event      string    `json:"event"`
	Ref        string    `json:"ref"`
	Base       string    `json:"base,omitempty"` // pull requests: the branch to merge into
	PR         int       `json:"pr,omitempty"`   // pull requests: the number
	SHA        string    `json:"sha"`
	Before     string    `json:"before,omitempty"` // pushes: the commit the branch was at before
	Parent     int64     `json:"parent,omitempty"` // on.after: the run whose end started this one
	Inputs     Inputs    `json:"inputs,omitempty"` // manual runs: --input values
	State      state.Run `json:"state"`
	Attempt    int       `json:"attempt"`
	Error      string    `json:"error,omitempty"`
	CreatedAt  int64     `json:"created_at"`
	UpdatedAt  int64     `json:"updated_at"`
	StartedAt  int64     `json:"started_at,omitempty"`
	FinishedAt int64     `json:"finished_at,omitempty"`
}

// Inputs are the name=value inputs of a manual run. In the database they
// are a JSON object.
type Inputs map[string]string

// Value implements driver.Valuer.
func (in Inputs) Value() (driver.Value, error) {
	if len(in) == 0 {
		return "{}", nil
	}
	data, err := json.Marshal(map[string]string(in))
	return string(data), err
}

// Scan implements sql.Scanner.
func (in *Inputs) Scan(src any) error {
	var data []byte
	switch v := src.(type) {
	case string:
		data = []byte(v)
	case []byte:
		data = v
	default:
		return fmt.Errorf("run inputs: unexpected %T", src)
	}
	m := map[string]string{}
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("run inputs: %w", err)
	}
	if len(m) == 0 {
		m = nil
	}
	*in = m
	return nil
}

// NewRun is what is needed to queue a run.
type NewRun struct {
	Repo, Event, Ref, SHA string
	Before                string // pushes only: the commit the branch was at before
	Parent                int64  // on.after only: the run whose end started this one
	Base                  string // pull requests only
	PR                    int    // pull requests only
	Inputs                Inputs // manual runs only
	Reason                string // why it was queued, for the audit trail; optional
}

// Move is a requested state change. From must match the current state.
type Move struct {
	From, To state.Run
	Actor    string // who asked: "webhook", "worker", "recovery", ...
	Reason   string // why; stored as the run's error when moving to failed or interrupted
}

// Transition is one entry of a run's audit trail.
type Transition struct {
	From   state.Run `json:"from"`
	To     state.Run `json:"to"`
	Actor  string    `json:"actor"`
	Reason string    `json:"reason,omitempty"`
	At     int64     `json:"at"`
}

const runColumns = `id, repo, event, ref, base, pr, sha, before_sha, parent_run, inputs, state, attempt, error,
	created_at, updated_at, started_at, finished_at`

func scanRun(row interface{ Scan(...any) error }) (Run, error) {
	var r Run
	err := row.Scan(&r.ID, &r.Repo, &r.Event, &r.Ref, &r.Base, &r.PR, &r.SHA, &r.Before, &r.Parent, &r.Inputs, &r.State, &r.Attempt, &r.Error,
		&r.CreatedAt, &r.UpdatedAt, &r.StartedAt, &r.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// CreateRun queues a new run and returns its ID.
func (db *DB) CreateRun(ctx context.Context, n NewRun, actor string) (int64, error) {
	var id int64
	err := db.tx(ctx, func(tx *sql.Tx) error {
		var err error
		id, err = insertRun(ctx, tx, n, actor)
		return err
	})
	return id, err
}

func insertRun(ctx context.Context, tx *sql.Tx, n NewRun, actor string) (int64, error) {
	t := now()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO runs (repo, event, ref, base, pr, sha, before_sha, parent_run, inputs, state, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.Repo, n.Event, n.Ref, n.Base, n.PR, n.SHA, n.Before, n.Parent, n.Inputs, state.Queued, t, t)
	if err != nil {
		return 0, fmt.Errorf("insert run: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	return id, recordTransition(ctx, tx, id, Move{From: "", To: state.Queued, Actor: actor, Reason: n.Reason}, t)
}

// Run returns one run.
func (db *DB) Run(ctx context.Context, id int64) (Run, error) {
	row := db.sql.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id = ?", id)
	return scanRun(row)
}

// RunsInState returns runs in state s, oldest first.
func (db *DB) RunsInState(ctx context.Context, s state.Run) ([]Run, error) {
	rows, err := db.sql.QueryContext(ctx, "SELECT "+runColumns+" FROM runs WHERE state = ? ORDER BY id", s)
	if err != nil {
		return nil, err
	}
	return collectRuns(rows)
}

func collectRuns(rows *sql.Rows) ([]Run, error) {
	defer rows.Close()
	var runs []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, r)
	}
	return runs, rows.Err()
}

// MoveRun changes a run's state, if the state machine allows it and the
// run is still in m.From. The change and its audit entry are one transaction.
func (db *DB) MoveRun(ctx context.Context, id int64, m Move) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		return moveRun(ctx, tx, id, m)
	})
}

func moveRun(ctx context.Context, tx *sql.Tx, id int64, m Move) error {
	if !state.CanMove(m.From, m.To) {
		return fmt.Errorf("run %d: moving from %s to %s is not allowed", id, m.From, m.To)
	}
	t := now()
	res, err := tx.ExecContext(ctx, `
		UPDATE runs SET
			state       = ?,
			updated_at  = ?,
			attempt     = attempt + CASE WHEN ? = 'running' THEN 1 ELSE 0 END,
			started_at  = CASE WHEN ? = 'running' THEN ? ELSE started_at END,
			finished_at = CASE WHEN ? IN ('success', 'failed', 'cancelled', 'skipped') THEN ? ELSE finished_at END,
			error       = CASE WHEN ? IN ('failed', 'interrupted') THEN ? ELSE error END
		WHERE id = ? AND state = ?`,
		m.To, t, m.To, m.To, t, m.To, t, m.To, m.Reason, id, m.From)
	if err != nil {
		return fmt.Errorf("move run %d: %w", id, err)
	}
	if changed, err := res.RowsAffected(); err != nil || changed == 0 {
		return fmt.Errorf("run %d is no longer %s: %w", id, m.From, ErrConflict)
	}
	if err := recordTransition(ctx, tx, id, m, t); err != nil {
		return err
	}
	return addRunEvent(ctx, tx, id, m)
}

func recordTransition(ctx context.Context, tx *sql.Tx, runID int64, m Move, at int64) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO run_transitions (run_id, from_state, to_state, actor, reason, at) VALUES (?, ?, ?, ?, ?, ?)`,
		runID, m.From, m.To, m.Actor, m.Reason, at)
	if err != nil {
		return fmt.Errorf("record transition of run %d: %w", runID, err)
	}
	if err := enqueueReport(ctx, tx, runID, at); err != nil {
		return fmt.Errorf("queue the GitHub report of run %d: %w", runID, err)
	}
	return nil
}

// Transitions returns a run's audit trail, oldest first.
func (db *DB) Transitions(ctx context.Context, runID int64) ([]Transition, error) {
	rows, err := db.sql.QueryContext(ctx,
		`SELECT from_state, to_state, actor, reason, at FROM run_transitions WHERE run_id = ? ORDER BY id`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Transition
	for rows.Next() {
		var t Transition
		if err := rows.Scan(&t.From, &t.To, &t.Actor, &t.Reason, &t.At); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, rows.Err()
}

// ClaimNextRun moves the oldest queued run to running and returns it.
// ok is false when nothing is queued. The database is the queue, so queued
// work survives any restart.
func (db *DB) ClaimNextRun(ctx context.Context, actor string) (run Run, ok bool, err error) {
	err = db.tx(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx,
			"SELECT "+runColumns+" FROM runs WHERE state = ? ORDER BY id LIMIT 1", state.Queued)
		run, err = scanRun(row)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := moveRun(ctx, tx, run.ID, Move{From: state.Queued, To: state.Running, Actor: actor}); err != nil {
			return err
		}
		ok = true
		run.State = state.Running
		run.Attempt++
		return nil
	})
	return run, ok, err
}

// RunFilter selects runs for ListRuns. Zero values match everything.
type RunFilter struct {
	Repo  string
	Limit int // default 20, at most 500
}

// ListRuns returns the newest runs matching f, newest first.
func (db *DB) ListRuns(ctx context.Context, f RunFilter) ([]Run, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 20
	}
	limit = min(limit, 500)
	rows, err := db.sql.QueryContext(ctx,
		"SELECT "+runColumns+" FROM runs WHERE (? = '' OR repo = ?) ORDER BY id DESC LIMIT ?",
		f.Repo, f.Repo, limit)
	if err != nil {
		return nil, err
	}
	return collectRuns(rows)
}
