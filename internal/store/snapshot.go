package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
)

// openReadOnly opens a database file without migrating it or writing to
// it, for backups and checks that must not change what they look at.
func openReadOnly(path string) (*sql.DB, error) {
	conn, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	conn.SetMaxOpenConns(1)
	return conn, nil
}

// OpenReadOnly opens an existing database for reading only: it is not
// migrated, and writes fail. Tools that look at a server's data while
// hero serve runs (support bundles) use it.
func OpenReadOnly(ctx context.Context, path string) (*DB, error) {
	conn, err := openReadOnly(path)
	if err != nil {
		return nil, err
	}
	if err := conn.PingContext(ctx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return &DB{sql: conn, path: path}, nil
}

// Snapshot writes a consistent copy of the database at path to dest,
// while hero serve may be using it, and returns its schema version.
func Snapshot(ctx context.Context, path, dest string) (schema int, err error) {
	conn, err := openReadOnly(path)
	if err != nil {
		return 0, err
	}
	defer func() { _ = conn.Close() }()
	if err := conn.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&schema); err != nil {
		return 0, fmt.Errorf("%s is not a heroci database: %w", path, err)
	}
	if _, err := conn.ExecContext(ctx, "VACUUM INTO ?", dest); err != nil {
		return 0, fmt.Errorf("snapshot %s: %w", path, err)
	}
	return schema, nil
}

// Check verifies a database file: SQLite's integrity check passes and its
// schema is one this hero can open. It returns the schema version.
func Check(ctx context.Context, path string) (schema int, err error) {
	conn, err := openReadOnly(path)
	if err != nil {
		return 0, err
	}
	defer func() { _ = conn.Close() }()
	var result string
	if err := conn.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return 0, fmt.Errorf("check %s: %w", path, err)
	}
	if result != "ok" {
		return 0, fmt.Errorf("%s is damaged: %s", path, result)
	}
	if err := conn.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&schema); err != nil {
		return 0, fmt.Errorf("%s is not a heroci database: %w", path, err)
	}
	if known := KnownSchema(); schema > known {
		return schema, fmt.Errorf("%s has schema version %d, but this hero knows only %d: use a newer hero", path, schema, known)
	}
	return schema, nil
}

// KnownSchema is the newest schema version this hero can open.
func KnownSchema() int {
	list, err := migrations()
	if err != nil {
		return 0 // the embedded files are checked by tests
	}
	return len(list)
}

// QuickCheck runs SQLite's quick integrity check on the open database and
// returns its schema version. It is fast enough to run while serving.
func (db *DB) QuickCheck(ctx context.Context) (schema int, err error) {
	var result string
	if err := db.sql.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result); err != nil {
		return 0, fmt.Errorf("check database: %w", err)
	}
	if result != "ok" {
		return 0, fmt.Errorf("database is damaged: %s", result)
	}
	return db.SchemaVersion(ctx)
}
