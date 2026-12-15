//go:build linux

// Package chaos kills a real `hero serve` process with SIGKILL at bad
// moments and checks that, after a restart, nothing is lost and every run
// reaches a correct final state. See RELIABILITY.md.
package chaos

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/github"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

var heroBinary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "hero-chaos-")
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

// world is one test setup: a source repo, a server config and a data dir.
type world struct {
	t       *testing.T
	dir     string
	sha     string
	secret  []byte
	addr    string
	process *exec.Cmd
}

const secret = "chaos-test-secret-0123456789"

func newWorld(t *testing.T, step string) *world {
	t.Helper()
	if testing.Short() {
		t.Skip("chaos tests are slow")
	}
	w := &world{t: t, dir: t.TempDir(), secret: []byte(secret)}
	src := filepath.Join(w.dir, "src")
	heroYML := "version: 1\non: { push: {} }\njobs:\n  work:\n    steps:\n      - run: |\n" + indent(step, 10)
	w.git(src, "init", "-q", "-b", "main")
	w.write(filepath.Join(src, "hero.yml"), heroYML, 0o600)
	w.git(src, "add", "hero.yml")
	w.git(src, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "first")
	w.sha = strings.TrimSpace(w.git(src, "rev-parse", "HEAD"))

	w.write(filepath.Join(w.dir, "secret"), secret, 0o600)
	w.write(filepath.Join(w.dir, "server.yml"), fmt.Sprintf(`version: 1
listen: 127.0.0.1:0
data_dir: %s
max_attempts: 3
shutdown_grace: 2s
repos:
  acme/app:
    clone_url: %s
    webhook_secret_file: %s
`, filepath.Join(w.dir, "data"), src, filepath.Join(w.dir, "secret")), 0o600)
	return w
}

func indent(s string, n int) string {
	pad := strings.Repeat(" ", n)
	return pad + strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n"+pad) + "\n"
}

func (w *world) write(path, content string, mode os.FileMode) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) git(dir string, args ...string) string {
	w.t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		w.t.Fatal(err)
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// start runs `hero serve` and waits until it is ready.
func (w *world) start() {
	w.t.Helper()
	cmd := exec.Command(heroBinary, "serve", "--config", filepath.Join(w.dir, "server.yml"))
	stderr, err := cmd.StderrPipe()
	if err != nil {
		w.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	w.process = cmd
	w.t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })

	ready := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.Contains(line, "hero serve ready") {
				_, addr, _ := strings.Cut(line, "listen=")
				addr, _, _ = strings.Cut(addr, " ")
				ready <- addr
			}
		}
	}()
	select {
	case w.addr = <-ready:
	case <-time.After(30 * time.Second):
		w.t.Fatal("hero serve did not become ready")
	}
}

// crash kills hero with SIGKILL: no cleanup code runs.
func (w *world) crash() {
	w.t.Helper()
	if err := w.process.Process.Signal(syscall.SIGKILL); err != nil {
		w.t.Fatal(err)
	}
	_ = w.process.Wait()
}

// push sends a signed push webhook and returns the HTTP status.
func (w *world) push(deliveryID string) int {
	w.t.Helper()
	body := fmt.Sprintf(`{"ref":"refs/heads/main","after":%q,"repository":{"full_name":"acme/app"}}`, w.sha)
	req, _ := http.NewRequest(http.MethodPost, "http://"+w.addr+"/webhook/github", strings.NewReader(body))
	req.Header.Set("X-GitHub-Delivery", deliveryID)
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set(github.SignatureHeader, github.Sign(w.secret, []byte(body)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// runs reads every run from the database, as a separate process would.
func (w *world) runs() []store.Run {
	w.t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(w.dir, "data", "hero.db"))
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var all []store.Run
	for id := int64(1); ; id++ {
		run, err := db.Run(context.Background(), id)
		if err != nil {
			return all
		}
		all = append(all, run)
	}
}

// waitUntil polls cond until it is true or the timeout passes.
func (w *world) waitUntil(what string, timeout time.Duration, cond func() bool) {
	w.t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			w.t.Fatalf("timed out waiting for %s; runs: %+v", what, w.runs())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func lines(path string) int {
	data, _ := os.ReadFile(path)
	return strings.Count(string(data), "\n")
}

// killProcessGroup stops a build left running after hero was killed.
// In production, systemd's KillMode=control-group does this.
func killProcessGroup(t *testing.T, pidFile string) {
	t.Helper()
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}

func TestKillDuringRunRetriesAndSucceeds(t *testing.T) {
	marks := filepath.Join(t.TempDir(), "attempts")
	pidFile := marks + ".pid"
	w := newWorld(t, fmt.Sprintf("echo $$ > %s\necho attempt >> %s\nsleep 2", pidFile, marks))

	w.start()
	if code := w.push("delivery-1"); code != http.StatusAccepted {
		t.Fatalf("webhook status %d", code)
	}
	w.waitUntil("the first attempt to start", 30*time.Second, func() bool { return lines(marks) == 1 })

	w.crash()
	killProcessGroup(t, pidFile)
	if runs := w.runs(); len(runs) != 1 || runs[0].State != state.Running {
		t.Fatalf("after the crash, runs = %+v; want one run still marked running", runs)
	}

	w.start()
	w.waitUntil("the run to finish", 60*time.Second, func() bool {
		runs := w.runs()
		return len(runs) == 1 && runs[0].State.Final()
	})

	run := w.runs()[0]
	if run.State != state.Success || run.Attempt != 2 {
		t.Errorf("run = %+v; want success on attempt 2", run)
	}
	if got := lines(marks); got != 2 {
		t.Errorf("the step ran %d times, want 2", got)
	}
	if entries, _ := os.ReadDir(filepath.Join(w.dir, "data", "work")); len(entries) != 0 {
		t.Errorf("worktrees left behind: %v", entries)
	}
}

func TestKillRightAfterAcknowledgeLosesNothing(t *testing.T) {
	marks := filepath.Join(t.TempDir(), "attempts")
	w := newWorld(t, "echo attempt >> "+marks)

	w.start()
	if code := w.push("delivery-1"); code != http.StatusAccepted {
		t.Fatalf("webhook status %d", code)
	}
	w.crash() // GitHub got its 202; heroci may not have processed anything yet

	w.start()
	// GitHub redelivers after a timeout it saw, or someone clicks "Redeliver".
	if code := w.push("delivery-1"); code != http.StatusAccepted {
		t.Fatalf("redelivery status %d", code)
	}
	w.waitUntil("the run to finish", 60*time.Second, func() bool {
		runs := w.runs()
		return len(runs) >= 1 && runs[0].State.Final()
	})
	time.Sleep(500 * time.Millisecond) // a duplicate run would have been queued by now

	runs := w.runs()
	if len(runs) != 1 || runs[0].State != state.Success {
		t.Errorf("runs = %+v; want exactly one successful run", runs)
	}
	if got := lines(marks); got != 1 {
		t.Errorf("the step ran %d times, want 1", got)
	}
}
