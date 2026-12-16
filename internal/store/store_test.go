package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// openTest opens a fresh database in a temporary directory.
func openTest(t *testing.T) *DB {
	t.Helper()
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestOpenAppliesAllMigrations(t *testing.T) {
	db := openTest(t)
	all, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	version, err := db.SchemaVersion(context.Background())
	if err != nil || version != len(all) {
		t.Fatalf("schema version = %d, %v; want %d", version, err, len(all))
	}
}

func TestOpenIsIdempotentAndUsesWAL(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hero.db")
	for range 2 {
		db, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		var mode string
		if err := db.sql.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
			t.Errorf("journal_mode = %q, %v; want wal", mode, err)
		}
		_ = db.Close()
	}
	// No pending migration on the second open, so no backup was written.
	backups, _ := filepath.Glob(path + ".backup-*")
	if len(backups) != 0 {
		t.Errorf("unexpected backups: %v", backups)
	}
}

func TestMigratingAnExistingDatabaseBacksItUpFirst(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hero.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	// Pretend the newest migration has not been applied yet.
	all, _ := migrations()
	if _, err := db.sql.ExecContext(ctx, "DELETE FROM schema_migrations WHERE version = ?", len(all)); err != nil {
		t.Fatal(err)
	}
	undoLastMigration(t, db, all[len(all)-1])
	_ = db.Close()

	db, err = Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	_ = db.Close()
	if len(all) > 1 {
		backups, _ := filepath.Glob(path + ".backup-v*")
		if len(backups) != 1 {
			t.Fatalf("backups = %v, want exactly one", backups)
		}
	}
}

// undoLastMigration drops the tables a migration created, so it can be applied again.
func undoLastMigration(t *testing.T, db *DB, m migration) {
	t.Helper()
	undo := func(stmt string) {
		if _, err := db.sql.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	for _, line := range strings.Split(m.sql, "\n") {
		if name, ok := strings.CutPrefix(line, "CREATE TABLE "); ok {
			name, _, _ = strings.Cut(name, " ")
			undo("DROP TABLE " + name)
		}
		// "ALTER TABLE runs ADD COLUMN base TEXT ..."
		if fields := strings.Fields(line); len(fields) > 5 && fields[0] == "ALTER" && fields[3] == "ADD" {
			undo("ALTER TABLE " + fields[2] + " DROP COLUMN " + fields[5])
		}
	}
}

func TestRefusesNewerSchema(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hero.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.sql.ExecContext(ctx, "INSERT INTO schema_migrations VALUES (999, 'future', 0)"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	if _, err := Open(ctx, path); err == nil || !strings.Contains(err.Error(), "newer hero") {
		t.Fatalf("err = %v, want a 'newer hero' error", err)
	}
}

func TestBackup(t *testing.T) {
	db := openTest(t)
	dest := filepath.Join(t.TempDir(), "copy.db")
	if err := db.Backup(context.Background(), dest); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dest); err != nil || info.Size() == 0 {
		t.Fatalf("backup missing or empty: %v", err)
	}
}
