package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServeCheck(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret")
	if err := os.WriteFile(secret, []byte("0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "server.yml")
	yml := "version: 1\nrepos:\n  acme/app:\n    clone_url: https://example.com/a.git\n    webhook_secret_file: " + secret + "\n"
	if err := os.WriteFile(config, []byte(yml), 0o600); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := runCLI(t, dir, "serve", "--check", "--config", config)
	if code != ExitOK || !strings.Contains(out, "is valid: 1 repository") {
		t.Errorf("exit %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}

	code, _, errOut = runCLI(t, dir, "serve", "--check", "--config", filepath.Join(dir, "missing.yml"))
	if code != ExitFailure || !strings.Contains(errOut, "HERO-E3003") {
		t.Errorf("missing config: exit %d, stderr: %s", code, errOut)
	}
}
