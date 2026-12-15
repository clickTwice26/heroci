package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// DB is heroci's state database.
type DB struct {
	sql  *sql.DB
	path string
}

// Open opens (or creates) the database at path and brings its schema up
// to date, backing it up first if it needs migrating.
func Open(ctx context.Context, path string) (*DB, error) {
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)" + // crash-safe; readers do not block the writer
		"&_pragma=synchronous(FULL)" + // a commit is on disk before it returns
		"&_pragma=foreign_keys(1)" +
		"&_pragma=busy_timeout(5000)"
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	// One connection: no "database is locked" races, and simple reasoning
	// about transactions. heroci writes little, so this is fast enough.
	conn.SetMaxOpenConns(1)

	db := &DB{sql: conn, path: path}
	if err := db.migrate(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return db, nil
}

// Close closes the database.
func (db *DB) Close() error {
	return db.sql.Close()
}

// tx runs fn in a transaction. It commits when fn returns nil and rolls
// back otherwise.
func (db *DB) tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback() // the original error matters more
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// Backup writes a consistent copy of the database to dest, while it is in use.
func (db *DB) Backup(ctx context.Context, dest string) error {
	if _, err := db.sql.ExecContext(ctx, "VACUUM INTO ?", dest); err != nil {
		return fmt.Errorf("back up database to %s: %w", dest, err)
	}
	return nil
}

// now is the current time as stored in the database: Unix milliseconds.
func now() int64 {
	return time.Now().UnixMilli()
}

// Ping checks that the database answers a query.
func (db *DB) Ping(ctx context.Context) error {
	var one int
	return db.sql.QueryRowContext(ctx, "SELECT 1").Scan(&one)
}
