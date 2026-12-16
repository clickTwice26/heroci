package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/clickTwice26/heroci/internal/store"
)

// server is a data directory with a database holding one run, a config
// and a key file, as on a real server.
type server struct {
	dir, db, config, key string
}

func newServer(t *testing.T, runs int) server {
	t.Helper()
	dir := t.TempDir()
	s := server{dir: dir, db: filepath.Join(dir, "data", "hero.db"), config: filepath.Join(dir, "etc", "server.yml"), key: filepath.Join(dir, "etc", "secrets.key")}
	for _, d := range []string{filepath.Dir(s.db), filepath.Dir(s.config)} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	db, err := store.Open(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	for range runs {
		_, _ = db.CreateRun(context.Background(), store.NewRun{Repo: "a/b", Event: "push", Ref: "main", SHA: "abc"}, "t")
	}
	_ = db.Close()
	_ = os.WriteFile(s.config, []byte("version: 1\n"), 0o640)
	_ = os.WriteFile(s.key, []byte("key\n"), 0o600)
	return s
}

func (s server) runs(t *testing.T) int {
	t.Helper()
	db, err := store.Open(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	runs, _ := db.ListRuns(context.Background(), store.RunFilter{})
	return len(runs)
}

func backupOf(t *testing.T, s server, keys bool) string {
	t.Helper()
	src := Source{DBPath: s.db, ConfigPath: s.config, HeroVersion: "test", TempDir: t.TempDir()}
	if keys {
		src.KeyFiles = []string{s.key}
	}
	path := filepath.Join(t.TempDir(), "backup.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Create(context.Background(), src, f)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if m.Schema != store.KnownSchema() || len(m.Files) != 2+len(src.KeyFiles) {
		t.Fatalf("manifest = %+v", m)
	}
	return path
}

func TestCreate(t *testing.T) {
	backupOf(t, newServer(t, 2), true) // checks the manifest
}
