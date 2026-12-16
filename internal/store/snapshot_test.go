package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSnapshotAndCheck(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := Open(ctx, filepath.Join(dir, "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.CreateRun(ctx, NewRun{Repo: "a/b", Event: "push", Ref: "main", SHA: "abc"}, "t"); err != nil {
		t.Fatal(err)
	}

	// The database stays open, as it is while hero serve runs.
	snap := filepath.Join(dir, "snap.db")
	schema, err := Snapshot(ctx, filepath.Join(dir, "hero.db"), snap)
	if err != nil || schema != KnownSchema() {
		t.Fatalf("Snapshot = %d, %v", schema, err)
	}
	if schema, err := Check(ctx, snap); err != nil || schema != KnownSchema() {
		t.Fatalf("Check = %d, %v", schema, err)
	}
	copyDB, err := Open(ctx, snap)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = copyDB.Close() }()
	if runs, _ := copyDB.ListRuns(ctx, RunFilter{}); len(runs) != 1 {
		t.Errorf("snapshot has %d runs", len(runs))
	}
}

func TestCheckRejectsWhatIsNotADatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	_ = os.WriteFile(path, []byte("not sqlite at all, just some text"), 0o600)
	if _, err := Check(context.Background(), path); err == nil {
		t.Error("garbage passed the check")
	}
}
