package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
)

func TestRestoreReplacesAndKeepsTheOld(t *testing.T) {
	from := newServer(t, 3)
	archive := backupOf(t, from, false)

	to := newServer(t, 1)
	r, err := Restore(context.Background(), archive, Target{DBPath: to.db, ConfigPath: to.config})
	if err != nil {
		t.Fatal(err)
	}
	if to.runs(t) != 3 {
		t.Errorf("restored database has %d runs", to.runs(t))
	}
	if _, err := os.Stat(r.OldDB); err != nil || !strings.Contains(r.OldDB, "before-restore") {
		t.Errorf("old database not kept: %q %v", r.OldDB, err)
	}
	if !strings.Contains(r.Config, "already the same") {
		t.Errorf("config: %s", r.Config)
	}
}

func TestRestoreOnANewServer(t *testing.T) {
	from := newServer(t, 2)
	archive := backupOf(t, from, true)
	_ = os.Remove(from.key) // lost with the old server

	dir := t.TempDir()
	to := Target{DBPath: filepath.Join(dir, "new", "data", "hero.db"), ConfigPath: filepath.Join(dir, "etc", "server.yml")}
	to.KeyPaths = func() ([]string, error) { return []string{from.key}, nil }
	r, err := Restore(context.Background(), archive, to)
	if err != nil {
		t.Fatal(err)
	}
	if r.OldDB != "" || !strings.HasPrefix(r.Config, "restored") || len(r.Keys) != 1 || !strings.HasPrefix(r.Keys[0], "restored") {
		t.Errorf("report = %+v", r)
	}
	if info, err := os.Stat(from.key); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("key: %v %v", info, err)
	}
}

func TestRestoreWritesKeysOnlyWhereTheConfigSays(t *testing.T) {
	from := newServer(t, 1)
	archive := backupOf(t, from, true)
	_ = os.Remove(from.key)
	to := newServer(t, 1)
	r, err := Restore(context.Background(), archive, Target{DBPath: to.db, ConfigPath: to.config,
		KeyPaths: func() ([]string, error) { return []string{"/etc/hero/other.key"}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(from.key); err == nil || len(r.Keys) != 1 || !strings.HasPrefix(r.Keys[0], "skipped") {
		t.Errorf("key written to a path server.yml does not name: %+v", r.Keys)
	}
}

func TestRestoreKeepsADifferentConfig(t *testing.T) {
	from := newServer(t, 1)
	archive := backupOf(t, from, false)
	to := newServer(t, 1)
	_ = os.WriteFile(to.config, []byte("version: 1\nworkers: 8\n"), 0o640)
	r, err := Restore(context.Background(), archive, Target{DBPath: to.db, ConfigPath: to.config})
	if err != nil || !strings.Contains(r.Config, "from-backup") {
		t.Fatalf("report %+v, %v", r, err)
	}
	if data, _ := os.ReadFile(to.config); !strings.Contains(string(data), "workers: 8") {
		t.Error("the existing config was overwritten")
	}
}

func TestRestoreRefuses(t *testing.T) {
	from := newServer(t, 1)
	archive := backupOf(t, from, false)
	to := newServer(t, 1)
	target := Target{DBPath: to.db, ConfigPath: to.config}

	running := target
	running.Running = func() bool { return true }
	if _, err := Restore(context.Background(), archive, running); !hasCode(err, errcode.Backup) {
		t.Errorf("restored under a running server: %v", err)
	}

	damaged := filepath.Join(t.TempDir(), "damaged.tar.gz")
	rewrite(t, archive, damaged, func(name string, data []byte) []byte {
		if name == dbName {
			data[len(data)/2] ^= 0xff
		}
		return data
	})
	if _, err := Restore(context.Background(), damaged, target); !hasCode(err, errcode.Backup) {
		t.Errorf("restored a damaged backup: %v", err)
	}

	evil := filepath.Join(t.TempDir(), "evil.tar.gz")
	writeArchive(t, evil, map[string][]byte{"../../etc/cron.d/x": []byte("* * * * * root sh")})
	if _, err := Restore(context.Background(), evil, target); !hasCode(err, errcode.Backup) {
		t.Errorf("accepted a path outside the backup: %v", err)
	}
	if _, err := Restore(context.Background(), from.config, target); !hasCode(err, errcode.Backup) {
		t.Errorf("accepted a file that is not a backup: %v", err)
	}
	if to.runs(t) != 1 {
		t.Error("a refused restore changed the database")
	}
}

func hasCode(err error, want errcode.Code) bool {
	code, ok := errcode.Of(err)
	return ok && code == want
}

// rewrite copies an archive, passing each member through change.
func rewrite(t *testing.T, src, dest string, change func(name string, data []byte) []byte) {
	t.Helper()
	f, _ := os.Open(src)
	defer func() { _ = f.Close() }()
	gz, _ := gzip.NewReader(f)
	tr := tar.NewReader(gz)
	members := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(tr)
		members[h.Name] = change(h.Name, buf.Bytes())
	}
	writeArchive(t, dest, members)
}

func writeArchive(t *testing.T, path string, members map[string][]byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for name, data := range members {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg})
		_, _ = tw.Write(data)
	}
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()
}
