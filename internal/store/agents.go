package store

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
)

// Agent states.
const (
	AgentPending = "pending" // added; waiting to join with its token
	AgentActive  = "active"
	AgentRevoked = "revoked"
)

// Agent is a machine that runs jobs for the server. Times are Unix
// milliseconds.
type Agent struct {
	Name        string   `json:"name"`
	Labels      []string `json:"labels"`
	State       string   `json:"state"`
	CertSerial  string   `json:"-"`
	CertExpires int64    `json:"cert_expires,omitempty"`
	LastSeen    int64    `json:"last_seen,omitempty"`
	CreatedAt   int64    `json:"created_at"`
	CreatedBy   string   `json:"created_by,omitempty"`
}

const agentColumns = `name, labels, state, cert_serial, cert_expires, last_seen, created_at, created_by`

func scanAgent(row interface{ Scan(...any) error }) (Agent, error) {
	var a Agent
	var labels string
	err := row.Scan(&a.Name, &labels, &a.State, &a.CertSerial, &a.CertExpires, &a.LastSeen, &a.CreatedAt, &a.CreatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	a.Labels = splitLabels(labels)
	return a, err
}

func splitLabels(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ",")
}

// hashToken stores join tokens as hashes, so the database alone cannot
// be used to join.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// AddAgent adds an agent waiting to join with token until expires. A
// revoked agent of the same name is replaced; any other is ErrConflict.
func (db *DB) AddAgent(ctx context.Context, name string, labels []string, token string, expires int64, by string) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		var state string
		err := tx.QueryRowContext(ctx, "SELECT state FROM agents WHERE name = ?", name).Scan(&state)
		switch {
		case err == nil && state != AgentRevoked:
			return ErrConflict
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO agents (name, labels, state, token_hash, token_expires, created_at, created_by)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, name, strings.Join(labels, ","), AgentPending, hashToken(token), expires, now(), by)
		return err
	})
}

// JoinAgent spends a join token: the pending agent name becomes active.
// A wrong, spent or expired token is ErrNotFound, whatever the reason, so
// the answer tells a guesser nothing.
func (db *DB) JoinAgent(ctx context.Context, name, token string) (Agent, error) {
	var a Agent
	err := db.tx(ctx, func(tx *sql.Tx) error {
		var hash string
		var expires int64
		var state string
		err := tx.QueryRowContext(ctx, "SELECT token_hash, token_expires, state FROM agents WHERE name = ?", name).Scan(&hash, &expires, &state)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		ok := subtle.ConstantTimeCompare([]byte(hash), []byte(hashToken(token))) == 1
		if !ok || hash == "" || state != AgentPending || now() > expires {
			return ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, "UPDATE agents SET state = ?, token_hash = '', last_seen = ? WHERE name = ?", AgentActive, now(), name); err != nil {
			return err
		}
		a, err = scanAgent(tx.QueryRowContext(ctx, "SELECT "+agentColumns+" FROM agents WHERE name = ?", name))
		return err
	})
	return a, err
}

// SetAgentCert records the agent's current certificate; earlier ones
// stop being accepted.
func (db *DB) SetAgentCert(ctx context.Context, name, serial string, expires int64) error {
	return db.exec1(ctx, "UPDATE agents SET cert_serial = ?, cert_expires = ? WHERE name = ? AND state = ?", serial, expires, name, AgentActive)
}

// TouchAgent records that the agent was just seen.
func (db *DB) TouchAgent(ctx context.Context, name string) error {
	return db.exec1(ctx, "UPDATE agents SET last_seen = ? WHERE name = ?", now(), name)
}

// RevokeAgent stops an agent at once: its certificate is refused from
// its next request on.
func (db *DB) RevokeAgent(ctx context.Context, name string) error {
	return db.exec1(ctx, "UPDATE agents SET state = ?, token_hash = '', cert_serial = '' WHERE name = ?", AgentRevoked, name)
}

// GetAgent returns one agent.
func (db *DB) GetAgent(ctx context.Context, name string) (Agent, error) {
	return scanAgent(db.sql.QueryRowContext(ctx, "SELECT "+agentColumns+" FROM agents WHERE name = ?", name))
}

// Agents returns every agent, by name.
func (db *DB) Agents(ctx context.Context) ([]Agent, error) {
	rows, err := db.sql.QueryContext(ctx, "SELECT "+agentColumns+" FROM agents ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Agent{}
	for rows.Next() {
		a, err := scanAgent(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

// exec1 runs a statement that must change exactly one row.
func (db *DB) exec1(ctx context.Context, query string, args ...any) error {
	res, err := db.sql.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrNotFound
	}
	return nil
}
