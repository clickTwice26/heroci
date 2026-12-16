//go:build unix

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/state"
)

// TestSecretsReachTheRunMasked sets a secret with the CLI, runs a job that
// uses it, and checks that the value worked and the log shows only ***.
func TestSecretsReachTheRunMasked(t *testing.T) {
	w := newWorld(t)
	key := filepath.Join(w.dir, "secrets.key")
	if code, out, errOut := w.hero("keygen", key); code != 0 {
		t.Fatalf("keygen: %s %s", out, errOut)
	}
	cfg := filepath.Join(w.dir, "server.yml")
	data, _ := os.ReadFile(cfg)
	w.write(cfg, strings.Replace(string(data), "shutdown_grace: 2s\n", "shutdown_grace: 2s\nsecrets_key_file: "+key+"\n", 1))

	src := filepath.Join(w.dir, "src")
	w.git(src, "checkout", "-q", "main")
	w.write(filepath.Join(src, "hero.yml"), `version: 1
jobs:
  build:
    secrets: [API_TOKEN]
    steps:
      - run: test "$API_TOKEN" = "tok-0123456789" && echo "token is $API_TOKEN"
`)
	w.git(src, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-am", "use a secret")
	w.serve()

	set := exec.Command(heroBinary, "secrets", "--repo", "acme/app", "set", "API_TOKEN")
	set.Env, set.Stdin = w.env, strings.NewReader("tok-0123456789\n")
	if out, err := set.CombinedOutput(); err != nil {
		t.Fatalf("secrets set: %v\n%s", err, out)
	}
	if _, out, _ := w.hero("secrets", "--repo", "acme/app"); !strings.Contains(out, "API_TOKEN") || strings.Contains(out, "tok-") {
		t.Errorf("secrets list:\n%s", out)
	}

	code, out, errOut := w.hero("run", "--remote", "--repo", "acme/app", "--branch", "main")
	if code != 0 || !strings.Contains(out, "token is ***") || strings.Contains(out, "tok-0123456789") {
		t.Fatalf("run: exit %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	if runs := w.runs(); runs[0].State != state.Success {
		t.Errorf("run = %+v", runs[0])
	}
	logs, _ := filepath.Glob(filepath.Join(w.dir, "data", "logs", "*", "*.log"))
	for _, l := range logs {
		if b, _ := os.ReadFile(l); strings.Contains(string(b), "tok-0123456789") {
			t.Errorf("%s holds the secret", l)
		}
	}
	for _, f := range []string{"hero.db", "hero.db-wal"} {
		db, _ := os.ReadFile(filepath.Join(w.dir, "data", f))
		if strings.Contains(string(db), "tok-0123456789") {
			t.Errorf("%s holds the secret in the clear", f)
		}
	}
}
