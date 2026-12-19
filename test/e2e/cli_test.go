//go:build unix

// Package e2e runs the real hero binary: a server with `hero serve`, and
// the CLI talking to it through the same path as over SSH. A stand-in for
// ssh runs the remote command (`hero rpc`) locally, so everything but the
// SSH connection itself is exercised.
package e2e

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

var heroBinary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "hero-e2e-")
	if err != nil {
		panic(err)
	}
	heroBinary = filepath.Join(dir, "hero")
	build := exec.Command("go", "build", "-o", heroBinary, "./cmd/hero")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		panic(fmt.Sprintf("build hero: %v\n%s", err, out))
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// fakeSSH ignores ssh's options and host and runs `hero rpc` locally.
const fakeSSH = `#!/bin/sh
exec "$HERO_BIN" rpc
`

type world struct {
	t   *testing.T
	dir string
	env []string // for CLI commands
}

func newWorld(t *testing.T) *world {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end tests build and run hero")
	}
	// Not t.TempDir: the server's socket lives in this folder, and the test
	// name in that path can push it past macOS's 104-byte socket limit.
	dir, err := os.MkdirTemp("", "hero")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	w := &world{t: t, dir: dir}
	src := filepath.Join(w.dir, "src")
	w.git(src, "init", "-q", "-b", "main")
	w.write(filepath.Join(src, "hero.yml"), "version: 1\njobs:\n  build:\n    steps:\n      - run: echo hello from the server\n")
	w.git(src, "add", ".")
	w.git(src, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "first")
	w.git(src, "checkout", "-q", "-b", "slow")
	w.write(filepath.Join(src, "hero.yml"), "version: 1\njobs:\n  build:\n    steps:\n      - run: echo starting; sleep 60\n")
	w.git(src, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-am", "slow")

	data := filepath.Join(w.dir, "data")
	w.write(filepath.Join(w.dir, "secret"), "e2e-secret-0123456789")
	w.write(filepath.Join(w.dir, "server.yml"), fmt.Sprintf(`version: 1
listen: 127.0.0.1:0
data_dir: %s
shutdown_grace: 2s
repos:
  acme/app:
    clone_url: %s
    webhook_secret_file: %s
`, data, src, filepath.Join(w.dir, "secret")))
	ssh := filepath.Join(w.dir, "ssh")
	w.write(ssh, fakeSSH)
	if err := os.Chmod(ssh, 0o700); err != nil {
		t.Fatal(err)
	}
	w.env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + w.dir,
		"HERO_SERVER=hero@ci.example.com",
		"HERO_SSH=" + ssh,
		"HERO_BIN=" + heroBinary,
		"HERO_SOCKET=" + filepath.Join(data, "hero.sock"),
	}
	return w
}

func (w *world) write(path, content string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) git(dir string, args ...string) {
	w.t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		w.t.Fatal(err)
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		w.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// serve starts hero serve and waits until it is ready. stop ends it the
// way systemd does, with SIGTERM.
func (w *world) serve() (stop func()) {
	w.t.Helper()
	cmd := exec.Command(heroBinary, "serve", "--config", filepath.Join(w.dir, "server.yml"))
	stderr, err := cmd.StderrPipe()
	if err != nil {
		w.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	ready := make(chan struct{})
	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			if strings.Contains(scanner.Text(), "hero serve ready") {
				close(ready)
			}
		}
	}()
	select {
	case <-ready:
	case <-time.After(30 * time.Second):
		w.t.Fatal("hero serve did not become ready")
	}
	return func() { _ = cmd.Process.Signal(syscall.SIGTERM); _ = cmd.Wait() }
}

// hero runs a CLI command and returns its exit code and output.
func (w *world) hero(args ...string) (code int, stdout, stderr string) {
	w.t.Helper()
	cmd := exec.Command(heroBinary, args...)
	cmd.Dir = w.dir
	cmd.Env = w.env
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode(), out.String(), errOut.String()
	}
	if err != nil {
		w.t.Fatal(err)
	}
	return 0, out.String(), errOut.String()
}

func (w *world) runs() []store.Run {
	w.t.Helper()
	code, out, errOut := w.hero("status", "--json")
	if code != 0 {
		w.t.Fatalf("hero status: exit %d: %s", code, errOut)
	}
	var runs []store.Run
	if err := json.Unmarshal([]byte(out), &runs); err != nil {
		w.t.Fatalf("status JSON: %v\n%s", err, out)
	}
	return runs
}

func TestCLIAgainstServer(t *testing.T) {
	w := newWorld(t)
	w.serve()

	// hero run --remote builds main on the server and shows its log.
	code, out, errOut := w.hero("run", "--remote", "--repo", "acme/app", "--branch", "main")
	if code != 0 || !strings.Contains(out, "hello from the server") {
		t.Fatalf("run --remote: exit %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	if runs := w.runs(); len(runs) != 1 || runs[0].State != state.Success || runs[0].Event != "manual" {
		t.Fatalf("runs = %+v", runs)
	}

	// hero rerun -f runs the same commit again.
	if code, out, errOut := w.hero("rerun", "1", "-f"); code != 0 || !strings.Contains(out, "hello from the server") {
		t.Fatalf("rerun -f: exit %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}

	// Following a slow run, cancelling it from another terminal.
	follow := exec.Command(heroBinary, "run", "--remote", "--repo", "acme/app", "--branch", "slow")
	follow.Env = w.env
	var followOut syncBuffer
	follow.Stdout, follow.Stderr = &followOut, &followOut
	if err := follow.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for !strings.Contains(followOut.String(), "starting") {
		if time.Now().After(deadline) {
			_ = follow.Process.Kill()
			t.Fatalf("slow run never started:\n%s", followOut.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if code, out, errOut := w.hero("cancel", "3"); code != 0 || out != "run 3 cancelled\n" {
		t.Errorf("cancel: exit %d, %q, %s", code, out, errOut)
	}
	err := follow.Wait()
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
		t.Errorf("following a cancelled run: %v\n%s", err, followOut.String())
	}

	// The full history of the cancelled run.
	code, out, _ = w.hero("status", "3")
	if code != 0 || !strings.Contains(out, "cancelled by cli") {
		t.Errorf("status 3: exit %d\n%s", code, out)
	}
	if code, out, _ := w.hero("logs", "3"); code != 0 || !strings.Contains(out, "starting") {
		t.Errorf("logs 3: exit %d\n%s", code, out)
	}
}

// syncBuffer is a bytes.Buffer that a running command writes to while the
// test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestCLIWithoutServerRunning(t *testing.T) {
	w := newWorld(t)
	code, _, errOut := w.hero("status")
	if code != 1 || !strings.Contains(errOut, "HERO-E4001") {
		t.Errorf("exit %d, stderr: %s", code, errOut)
	}
}
