//go:build unix

package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPackUnpackRoundTrip(t *testing.T) {
	src := t.TempDir()
	write(t, src, "node_modules/a/index.js", "a")
	write(t, src, "dist/app", "binary")
	if err := os.Symlink("a/index.js", filepath.Join(src, "node_modules", "main.js")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(src, "node_modules", "evil")); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	missing, err := Pack(&buf, src, []string{"node_modules", "dist/app", "nope"})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0] != "nope" {
		t.Errorf("missing = %v", missing)
	}

	dst := t.TempDir()
	if err := Unpack(&buf, dst); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"node_modules/a/index.js": "a", "dist/app": "binary", "node_modules/main.js": "a"} {
		got, err := os.ReadFile(filepath.Join(dst, name))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v", name, got, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(dst, "node_modules", "evil")); err == nil {
		t.Error("a link out of the workspace was packed")
	}
}

// tarOf builds a malicious archive by hand.
func tarOf(t *testing.T, hdrs ...*tar.Header) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, h := range hdrs {
		if h.Typeflag == tar.TypeReg {
			h.Size = 1
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			_, _ = tw.Write([]byte("x"))
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	return &buf
}

func TestUnpackRefusesEscapes(t *testing.T) {
	cases := map[string][]*tar.Header{
		"dot-dot":      {{Name: "../x", Typeflag: tar.TypeReg, Mode: 0o600}},
		"absolute":     {{Name: "/tmp/x", Typeflag: tar.TypeReg, Mode: 0o600}},
		"link out":     {{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "../../etc"}},
		"through link": {{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "."}, {Name: "l/x", Typeflag: tar.TypeReg, Mode: 0o600}},
	}
	for name, hdrs := range cases {
		if err := Unpack(tarOf(t, hdrs...), t.TempDir()); err == nil {
			t.Errorf("%s: Unpack worked", name)
		}
	}
}

// A repository can commit a symlink where the cache will be restored.
func TestUnpackRefusesExistingSymlink(t *testing.T) {
	outside := t.TempDir()
	root := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "node_modules")); err != nil {
		t.Fatal(err)
	}
	err := Unpack(tarOf(t, &tar.Header{Name: "node_modules/x", Typeflag: tar.TypeReg, Mode: 0o600}), root)
	if err == nil {
		t.Error("wrote through a symlink in the workspace")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("files written outside: %v", entries)
	}
}
