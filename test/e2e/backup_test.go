//go:build unix

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBackupAndRestore backs up a live server, loses its database,
// restores it, and finds the runs again; hero doctor agrees.
func TestBackupAndRestore(t *testing.T) {
	w := newWorld(t)
	cfg := filepath.Join(w.dir, "server.yml")
	stop := w.serve()
	if code, _, errOut := w.hero("run", "--remote", "--repo", "acme/app", "--branch", "main"); code != 0 {
		t.Fatalf("run: %s", errOut)
	}
	archive := filepath.Join(w.dir, "backup.tar.gz")
	if code, out, errOut := w.hero("backup", "--config", cfg, "--out", archive); code != 0 || !strings.Contains(out, "backup written") {
		t.Fatalf("backup of a live server: %s %s", out, errOut)
	}

	if code, _, errOut := w.hero("restore", "--config", cfg, archive); code == 0 || !strings.Contains(errOut, "stop it first") {
		t.Errorf("restore under a running server: exit %d %s", code, errOut)
	}
	stop()
	db := filepath.Join(w.dir, "data", "hero.db")
	for _, f := range []string{db, db + "-wal", db + "-shm"} {
		_ = os.Remove(f) // the disk died
	}
	if code, out, errOut := w.hero("restore", "--config", cfg, archive); code != 0 || !strings.Contains(out, "restored the database") {
		t.Fatalf("restore: %s %s", out, errOut)
	}

	w.serve()
	if runs := w.runs(); len(runs) != 1 || runs[0].Repo != "acme/app" {
		t.Errorf("runs after restore: %+v", runs)
	}
	code, out, _ := w.hero("doctor", "--config", cfg)
	if !strings.Contains(out, "✓ database") || !strings.Contains(out, "✓ hero serve") {
		t.Errorf("doctor: exit %d\n%s", code, out)
	}
	if code, out, _ := w.hero("doctor"); !strings.Contains(out, "✓ connection") || !strings.Contains(out, "✓ database") {
		t.Errorf("doctor over SSH: exit %d\n%s", code, out)
	}
}
