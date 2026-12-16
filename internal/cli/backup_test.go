//go:build unix

package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/secrets"
	"github.com/clickTwice26/heroci/internal/store"
)

// oldServer is a server's config and database, as backup sees them.
func oldServer(t *testing.T) (config, keyFile string) {
	t.Helper()
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	keyFile = filepath.Join(dir, "secrets.key")
	if err := secrets.GenerateKeyFile(keyFile); err != nil {
		t.Fatal(err)
	}
	config = filepath.Join(dir, "server.yml")
	_ = os.WriteFile(config, fmt.Appendf(nil, "version: 1\ndata_dir: %s\nsecrets_key_file: %s\nrepos: {}\n", data, keyFile), 0o640)
	_ = os.MkdirAll(data, 0o750)
	db, err := store.Open(context.Background(), filepath.Join(data, "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = db.CreateRun(context.Background(), store.NewRun{Repo: "a/b", Event: "push", Ref: "main", SHA: "abc"}, "t")
	_ = db.Close()
	return config, keyFile
}

func TestBackupAndRestoreToANewServer(t *testing.T) {
	config, keyFile := oldServer(t)
	archive := filepath.Join(t.TempDir(), "b.tar.gz")
	code, out, errOut := runCLI(t, t.TempDir(), "backup", "--config", config, "--out", archive, "--include-keys")
	if code != 0 || !strings.Contains(out, "backup written") {
		t.Fatalf("backup: %d %s %s", code, out, errOut)
	}

	// The new server has nothing yet. Its config comes from the backup;
	// rewrite paths so the test does not depend on the old directory.
	data, _ := os.ReadFile(config)
	oldDir := filepath.Dir(config)
	_ = os.RemoveAll(oldDir)
	newConfig := filepath.Join(oldDir, "server.yml") // same paths, now empty
	code, out, errOut = runCLI(t, t.TempDir(), "restore", "--config", newConfig, archive)
	if code != 0 {
		t.Fatalf("restore: %d %s %s", code, out, errOut)
	}
	if restored, _ := os.ReadFile(newConfig); string(restored) != string(data) {
		t.Errorf("config not restored:\n%s", restored)
	}
	if _, err := secrets.LoadKey(keyFile); err != nil {
		t.Errorf("key not restored: %v", err)
	}
	db, err := store.Open(context.Background(), filepath.Join(oldDir, "data", "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if runs, _ := db.ListRuns(context.Background(), store.RunFilter{}); len(runs) != 1 {
		t.Errorf("restored %d runs", len(runs))
	}
}

func TestBackupWithoutKeysSaysWhatIsMissing(t *testing.T) {
	config, keyFile := oldServer(t)
	code, out, _ := runCLI(t, t.TempDir(), "backup", "--config", config)
	if code != 0 || !strings.Contains(out, keyFile) || !strings.Contains(out, filepath.Join("backups", "hero-")) {
		t.Errorf("backup: %d %s", code, out)
	}
}
