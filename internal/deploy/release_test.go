//go:build unix

package deploy

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repoWith makes a fake repository checkout with the given files.
func repoWith(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func newReleaseProvider(t *testing.T, log *bytes.Buffer) *releaseProvider {
	t.Helper()
	return &releaseProvider{
		to:      filepath.Join(t.TempDir(), "srv"),
		files:   []string{"bin/app", "static"},
		restart: `echo "restarted $HERO_RELEASE"`,
		keep:    2,
		sh:      shell{env: []string{"PATH=" + os.Getenv("PATH")}, out: log},
	}
}

func liveContent(t *testing.T, p *releaseProvider) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(p.to, "current", "bin", "app"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestReleaseActivateAndRollback(t *testing.T) {
	ctx := context.Background()
	var log bytes.Buffer
	p := newReleaseProvider(t, &log)

	v1 := Release{ID: "00000001-aaaaaaa", Source: repoWith(t, map[string]string{"bin/app": "v1", "static/a.css": "css", "README": "not copied"})}
	v2 := Release{ID: "00000002-bbbbbbb", Source: repoWith(t, map[string]string{"bin/app": "v2", "static/a.css": "css"})}
	for _, r := range []Release{v1, v2} {
		dir, err := p.Prepare(ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "README")); err == nil {
			t.Error("a file not listed in files: was copied")
		}
		// Preparing twice (after a crash) is harmless.
		if _, err := p.Prepare(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Lstat(filepath.Join(p.to, "current")); err == nil {
		t.Fatal("prepare changed what is live")
	}

	if err := p.Activate(ctx, v1); err != nil {
		t.Fatal(err)
	}
	if err := p.Activate(ctx, v2); err != nil {
		t.Fatal(err)
	}
	if got := liveContent(t, p); got != "v2" {
		t.Errorf("live = %q, want v2", got)
	}
	if info, _ := os.Stat(filepath.Join(p.to, "current", "bin", "app")); info.Mode().Perm()&0o100 == 0 {
		t.Error("the executable bit was lost")
	}
	if err := p.Rollback(ctx, v1); err != nil {
		t.Fatal(err)
	}
	if got := liveContent(t, p); got != "v1" {
		t.Errorf("live after rollback = %q, want v1", got)
	}
	if !strings.Contains(log.String(), "restarted 00000001-aaaaaaa") {
		t.Errorf("restart did not run with HERO_RELEASE:\n%s", log.String())
	}
}

func TestReleaseCleanupKeepsProtected(t *testing.T) {
	ctx := context.Background()
	p := newReleaseProvider(t, &bytes.Buffer{})
	src := repoWith(t, map[string]string{"bin/app": "x", "static/a": "y"})
	for _, id := range []string{"00000001-a", "00000002-b", "00000003-c", "00000004-d"} {
		if _, err := p.Prepare(ctx, Release{ID: id, Source: src}); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Cleanup(ctx, []string{"00000001-a"}); err != nil { // e.g. the last good one
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(p.to, "releases"))
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if strings.Join(left, ",") != "00000001-a,00000003-c,00000004-d" {
		t.Errorf("left = %v", left)
	}
}

func TestReleaseNeverCopiesServerFiles(t *testing.T) {
	ctx := context.Background()
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("server secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	// A symlink inside a copied directory is copied as a link.
	src := repoWith(t, map[string]string{"bin/app": "x", "static/a": "y"})
	if err := os.Symlink(secret, filepath.Join(src, "static", "leak")); err != nil {
		t.Fatal(err)
	}
	p := newReleaseProvider(t, &bytes.Buffer{})
	dir, err := p.Prepare(ctx, Release{ID: "00000001-a", Source: src})
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(dir, "static", "leak")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("symlink was not kept as a link: %v %v", info, err)
	}

	// A path that goes through a symlinked directory is refused.
	src2 := repoWith(t, map[string]string{"bin/app": "x"})
	if err := os.Symlink(filepath.Dir(secret), filepath.Join(src2, "static")); err != nil {
		t.Fatal(err)
	}
	p.files = []string{"static/secret"}
	if _, err := p.Prepare(ctx, Release{ID: "00000002-b", Source: src2}); err == nil || !strings.Contains(err.Error(), "escapes") {
		t.Errorf("err = %v, want refusal", err)
	}
}

func TestReleaseFolderNotAllowed(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may write anywhere")
	}
	to := t.TempDir()
	if err := os.Chmod(to, 0o500); err != nil {
		t.Fatal(err)
	}
	p := &releaseProvider{to: to, files: []string{"app"}}
	_, err := p.Prepare(context.Background(), Release{ID: "00000001-a", Source: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "sudo hero app allow <service> --to "+to) {
		t.Errorf("err = %v, want what to run", err)
	}
}
