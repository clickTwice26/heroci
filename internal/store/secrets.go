package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// SecretInfo describes a stored secret, without its value.
type SecretInfo struct {
	Repo      string `json:"repo"`
	Name      string `json:"name"`
	UpdatedAt int64  `json:"updated_at"`
	UpdatedBy string `json:"updated_by"`
}

// SetSecret stores a sealed secret, replacing any earlier value.
func (db *DB) SetSecret(ctx context.Context, repo, name string, sealed []byte, by string) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO secrets (repo, name, sealed, updated_at, updated_by) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (repo, name) DO UPDATE SET sealed = excluded.sealed, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			repo, name, sealed, now(), by)
		return err
	})
}

// DeleteSecret removes a secret. It reports whether there was one.
func (db *DB) DeleteSecret(ctx context.Context, repo, name string) (bool, error) {
	var n int64
	err := db.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM secrets WHERE repo = ? AND name = ?", repo, name)
		if err == nil {
			n, err = res.RowsAffected()
		}
		return err
	})
	return n > 0, err
}

// Secrets lists the secrets of repo ("" for every repository), by name.
func (db *DB) Secrets(ctx context.Context, repo string) ([]SecretInfo, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT repo, name, updated_at, updated_by FROM secrets
		WHERE ? = '' OR repo = ? ORDER BY repo, name`, repo, repo)
	if err != nil {
		return nil, fmt.Errorf("list secrets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	list := []SecretInfo{}
	for rows.Next() {
		var s SecretInfo
		if err := rows.Scan(&s.Repo, &s.Name, &s.UpdatedAt, &s.UpdatedBy); err != nil {
			return nil, err
		}
		list = append(list, s)
	}
	return list, rows.Err()
}

// SealedSecrets returns the sealed values of the named secrets of repo
// that exist; missing names are left out.
func (db *DB) SealedSecrets(ctx context.Context, repo string, names []string) (map[string][]byte, error) {
	found := map[string][]byte{}
	for _, name := range names {
		var sealed []byte
		err := db.sql.QueryRowContext(ctx, "SELECT sealed FROM secrets WHERE repo = ? AND name = ?", repo, name).Scan(&sealed)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return nil, fmt.Errorf("read secret %s: %w", name, err)
		default:
			found[name] = sealed
		}
	}
	return found, nil
}
