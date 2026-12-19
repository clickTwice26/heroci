package server

import (
	"bytes"
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/agentapi"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/store"
)

// withAgent returns a database with one active agent.
func withAgent(t *testing.T, name string, labels ...string) *store.DB {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if err := db.AddAgent(ctx, name, labels, "tok", time.Now().Add(time.Hour).UnixMilli(), "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.JoinAgent(ctx, name, "tok"); err != nil {
		t.Fatal(err)
	}
	return db
}

func gpuJob() *pipeline.Job {
	return &pipeline.Job{ID: "train", Name: "train", RunsOn: []string{"gpu"}, Secrets: []string{"TOKEN"}}
}

func remoteOpts(log *bytes.Buffer) runner.Options {
	return runner.Options{Log: runner.NewLog(&syncWriter{w: log}), Secrets: map[string]string{"TOKEN": "t", "OTHER": "o"}}
}

type syncWriter struct {
	mu sync.Mutex
	w  *bytes.Buffer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

func TestDispatchToMatchingAgent(t *testing.T) {
	db := withAgent(t, "box", "linux", "gpu")
	d := newDispatcher(db)
	var log bytes.Buffer

	agent, _ := db.GetAgent(context.Background(), "box")
	go func() {
		task := d.claim(context.Background(), agent)
		if task == nil {
			return
		}
		if task.wire.Secrets["OTHER"] != "" || task.wire.Secrets["TOKEN"] != "t" {
			d.finish(task.wire.ID, "box", agentapi.Result{Status: runner.Failed, Error: "secrets not filtered"})
			return
		}
		if _, ok := d.task(task.wire.ID, "intruder"); ok {
			d.finish(task.wire.ID, "box", agentapi.Result{Status: runner.Failed, Error: "another agent saw the task"})
			return
		}
		if !d.finish(task.wire.ID, "box", agentapi.Result{Status: runner.Success}) {
			panic("task vanished")
		}
	}()

	status, _, err := d.Run(context.Background(), store.Run{ID: 1, Repo: "acme/app"}, gpuJob(), remoteOpts(&log))
	if status != runner.Success || err != nil {
		t.Errorf("status %v, %v\n%s", status, err, log.String())
	}
}

func TestDispatchWithoutMatchingAgent(t *testing.T) {
	d := newDispatcher(withAgent(t, "box", "linux"))
	var log bytes.Buffer
	status, _, err := d.Run(context.Background(), store.Run{ID: 1}, gpuJob(), remoteOpts(&log))
	if code, _ := errcode.Of(err); status != runner.Failed || code != errcode.NoRunner {
		t.Errorf("status %v, %v", status, err)
	}
}

func TestDispatchNoticesLostAgent(t *testing.T) {
	db := withAgent(t, "box", "gpu")
	d := newDispatcher(db)
	var mu sync.Mutex
	clock := time.Now()
	d.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	agent, _ := db.GetAgent(context.Background(), "box")
	go func() {
		if d.claim(context.Background(), agent) != nil {
			mu.Lock()
			clock = clock.Add(agentapi.LostAfter + time.Second) // the agent goes silent
			mu.Unlock()
		}
	}()
	var log bytes.Buffer
	status, _, err := d.Run(context.Background(), store.Run{ID: 1}, gpuJob(), remoteOpts(&log))
	if status != runner.Failed || err == nil {
		t.Errorf("status %v, %v", status, err)
	}
}

func TestDispatchCancel(t *testing.T) {
	db := withAgent(t, "box", "gpu")
	d := newDispatcher(db)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	var log bytes.Buffer
	if status, _, _ := d.Run(ctx, store.Run{ID: 1}, gpuJob(), remoteOpts(&log)); status != runner.Cancelled {
		t.Errorf("status %v", status)
	}
	if len(d.tasks) != 0 || len(d.queue) != 0 {
		t.Errorf("task left behind: %d, %d", len(d.tasks), len(d.queue))
	}
}
