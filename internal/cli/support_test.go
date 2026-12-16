package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSupportBundle(t *testing.T) {
	out := filepath.Join(t.TempDir(), "b.tar.gz")
	code, stdout, stderr := runCLI(t, t.TempDir(), "support-bundle", "--config", filepath.Join(t.TempDir(), "missing.yml"), "--out", out)
	if code != ExitOK || !strings.Contains(stdout, "version.txt") || !strings.Contains(stdout, "server.yml.error.txt") {
		t.Errorf("exit %d:\n%s%s", code, stdout, stderr)
	}
	// Never overwrites: a second bundle to the same file fails.
	if code, _, _ := runCLI(t, t.TempDir(), "support-bundle", "--config", "x", "--out", out); code == ExitOK {
		t.Error("overwrote an existing file")
	}
}
