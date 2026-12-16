//go:build unix

package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/github"
	"github.com/clickTwice26/heroci/internal/rpc"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

// gitRepo makes a source repository with one commit of heroYML and
// returns its path and the commit SHA.
func gitRepo(t *testing.T, heroYML string) (dir, sha string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hero.yml"), []byte(heroYML), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "hero.yml"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "first"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return dir, strings.TrimSpace(string(out))
}

func TestServerEndToEnd(t *testing.T) {
	src, sha := gitRepo(t, "version: 1\non: { push: {} }\njobs:\n  test:\n    steps: [{run: echo hello from hero}]\n")
	dataDir := t.TempDir()
	yml := fmt.Sprintf("version: 1\nlisten: 127.0.0.1:0\ndata_dir: %s\nshutdown_grace: 5s\n", dataDir) +
		strings.Replace(minimalServerConfig, "version: 1\n", "", 1)
	yml = strings.Replace(yml, "https://github.com/acme/app.git", src, 1)
	cfg, err := LoadConfig(writeConfig(t, yml, 0o600))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	srv, err := New(ctx, cfg, "test", quiet)
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx) }()
	base := "http://" + srv.Addr()

	resp, err := http.Get(base + "/healthz")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz: %v %v", resp, err)
	}
	_ = resp.Body.Close()

	body := pushBody("acme/app", "refs/heads/main", sha)
	req, _ := http.NewRequest(http.MethodPost, base+"/webhook/github", strings.NewReader(body))
	req.Header.Set("X-GitHub-Delivery", "e2e-1")
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set(github.SignatureHeader, github.Sign(cfg.Repos["acme/app"].Secret(), []byte(body)))
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusAccepted {
		t.Fatalf("webhook: %v %v", resp, err)
	}
	_ = resp.Body.Close()

	run := waitForRun(t, filepath.Join(dataDir, "hero.db"), 30*time.Second)
	if run.State != state.Success || run.SHA != sha {
		t.Errorf("run = %+v, want success for %s", run, sha)
	}
	log, _ := os.ReadFile(filepath.Join(dataDir, "logs", "1", "attempt-1.log"))
	if !strings.Contains(string(log), "hello from hero") {
		t.Errorf("run log:\n%s", log)
	}

	// The CLI's view, through the control socket.
	conn, err := net.Dial("unix", SocketPath(dataDir))
	if err != nil {
		t.Fatal(err)
	}
	client := rpc.NewClient(conn)
	var runs []store.Run
	if err := client.Call(ctx, "runs.list", nil, &runs); err != nil || len(runs) != 1 || runs[0].State != state.Success {
		t.Errorf("runs.list over the socket = %+v, %v", runs, err)
	}
	_ = client.Close()

	// A second daemon on the same data directory must refuse to start.
	if second, err := New(ctx, cfg, "test", quiet); err == nil {
		_ = second.db.Close()
		t.Error("a second hero serve started on the same data directory")
	}

	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Errorf("Serve returned %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Serve did not shut down")
	}
}

// waitForRun waits until run 1 reaches a final state, reading the database
// as a separate connection, like an operator would.
func waitForRun(t *testing.T, dbPath string, timeout time.Duration) store.Run {
	t.Helper()
	db, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if run, err := db.Run(context.Background(), 1); err == nil && run.State.Final() {
			return run
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("run did not finish")
	return store.Run{}
}
