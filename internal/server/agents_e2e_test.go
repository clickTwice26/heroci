//go:build unix

package server

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/agent"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/store"
)

// TestRealAgent joins a real agent to the agents port and runs a job on
// it: source down, log and artifacts up.
func TestRealAgent(t *testing.T) {
	e := newAgentEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	token := "box.s3cret-token"
	if err := e.db.AddAgent(ctx, "box", []string{"gpu"}, token, time.Now().Add(time.Hour).UnixMilli(), "test"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := agent.Join(ctx, dir, e.addr, token, "sha256:wrong"); err == nil {
		t.Fatal("joined a server with the wrong CA fingerprint")
	}
	if _, err := agent.Join(ctx, dir, e.addr, token, e.srv.ca.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	a := &agent.Agent{Dir: dir, WorkDir: t.TempDir(), Env: []string{"PATH=" + os.Getenv("PATH")}, Grace: time.Second, Logger: quiet}
	go func() { _ = a.Run(ctx) }()

	workspace := t.TempDir()
	_ = os.WriteFile(filepath.Join(workspace, "input.txt"), []byte("data"), 0o600)
	job := &pipeline.Job{
		ID: "train", Name: "train", RunsOn: []string{"gpu"}, Timeout: time.Minute, Secrets: []string{"TOKEN"},
		Artifacts: &pipeline.Artifacts{Paths: []string{"model.bin"}, When: "success"},
		Steps: []pipeline.Step{{Name: "train", Timeout: 30 * time.Second,
			Run: `echo "token is $TOKEN"; cat input.txt > model.bin; echo "size=4" >> "$HERO_OUTPUT"`}},
	}
	var log bytes.Buffer
	opts := remoteOpts(&log)
	opts.Dir = workspace
	opts.Secrets = map[string]string{"TOKEN": "hunter2"}
	status, outputs, err := e.srv.dispatch.Run(ctx, store.Run{ID: 1, Repo: "acme/app"}, job, opts)
	if status != runner.Success || outputs["size"] != "4" {
		t.Fatalf("status %v, outputs %v, %v\n%s", status, outputs, err, log.String())
	}
	if got, _ := os.ReadFile(filepath.Join(workspace, "model.bin")); string(got) != "data" {
		t.Errorf("artifact = %q", got)
	}
	out := log.String()
	if !strings.Contains(out, "running on agent box") || !strings.Contains(out, "token is") {
		t.Errorf("log:\n%s", out)
	}
	if strings.Contains(out, "hunter2") {
		t.Errorf("secret value in the log:\n%s", out)
	}
}
