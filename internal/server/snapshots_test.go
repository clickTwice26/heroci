package server

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/store"
)

func TestSnapshots(t *testing.T) {
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	clock := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s := &snapshotter{db: db, dir: filepath.Join(t.TempDir(), "backups"), logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		now: func() time.Time { return clock }}

	for day := range 10 {
		clock = time.Date(2026, 12, 1+day, 0, 0, 0, 0, time.UTC)
		if err := s.once(context.Background()); err != nil {
			t.Fatal(err)
		}
		// Snapshot files have the real mtime; age the newest so it is due.
		names, _ := s.list()
		_ = os.Chtimes(filepath.Join(s.dir, names[len(names)-1]), clock, clock)
	}
	names, _ := s.list()
	if len(names) != keepSnapshots || names[len(names)-1] != "hero-auto-20261210T000000Z.db" {
		t.Errorf("snapshots = %v", names)
	}

	// Not due yet: nothing new.
	if err := s.once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.list(); len(again) != keepSnapshots || again[len(again)-1] != names[len(names)-1] {
		t.Errorf("took a snapshot that was not due: %v", again)
	}
	if _, err := store.Check(context.Background(), filepath.Join(s.dir, names[0])); err != nil {
		t.Errorf("snapshot is not a usable database: %v", err)
	}
}
