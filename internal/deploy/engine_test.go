//go:build unix

package deploy

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/store"
)

type engineEnv struct {
	t      *testing.T
	engine *Engine
	db     *store.DB
	to     string
	log    bytes.Buffer
}

func newEngineEnv(t *testing.T) *engineEnv {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	e := &engineEnv{t: t, db: db, to: filepath.Join(t.TempDir(), "srv")}
	e.engine = &Engine{DB: db, Env: []string{"PATH=" + os.Getenv("PATH")}, lockPoll: 10 * time.Millisecond}
	return e
}

// settings deploys app and, if present, the "healthy" marker; the health
// check passes only when the release has the marker.
func (e *engineEnv) settings() *config.Deploy {
	return &config.Deploy{
		Provider: config.ProviderRelease,
		Files:    []string{"app", "healthy"},
		To:       e.to,
		Health: &config.Health{
			Command:   "test -f healthy",
			Timeout:   config.Duration(200 * time.Millisecond),
			StableFor: config.Duration(20 * time.Millisecond),
			Interval:  config.Duration(5 * time.Millisecond),
		},
	}
}

// deploy deploys a source with the given app content for a new run.
func (e *engineEnv) deploy(content string, healthy bool, edit func(*Request)) Outcome {
	e.t.Helper()
	files := map[string]string{"app": content}
	if healthy {
		files["healthy"] = ""
	}
	src := repoWith(e.t, files)
	runID, err := e.db.CreateRun(context.Background(), store.NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: "sha-" + content}, "test")
	if err != nil {
		e.t.Fatal(err)
	}
	req := Request{RunID: runID, Repo: "acme/app", Env: "prod", SHA: "sha-" + content, Source: src, Config: e.settings(), Auto: true}
	if !healthy {
		req.Config.Files = []string{"app"} // no marker to copy
	}
	if edit != nil {
		edit(&req)
	}
	out, err := e.engine.Deploy(context.Background(), req, runner.NewLog(&e.log))
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *engineEnv) live() string {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.to, "current", "app"))
	if err != nil {
		return ""
	}
	return string(data)
}

func (e *engineEnv) environment() store.Environment {
	env, err := e.db.Environment(context.Background(), "acme/app", "prod")
	if err != nil {
		e.t.Fatal(err)
	}
	return env
}

func TestDeploySuccessThenRollback(t *testing.T) {
	e := newEngineEnv(t)
	first := e.deploy("v1", true, nil)
	if first.State != store.DeploySuccess || e.live() != "v1" {
		t.Fatalf("first deploy = %+v, live %q\n%s", first, e.live(), e.log.String())
	}

	bad := e.deploy("v2", false, nil)
	if bad.State != store.DeployRolledBack || !strings.Contains(bad.Reason, "health check") {
		t.Errorf("bad deploy = %+v", bad)
	}
	if e.live() != "v1" {
		t.Errorf("live after rollback = %q, want v1", e.live())
	}
	env := e.environment()
	if env.CurrentRelease != env.LastGoodRelease || env.FailuresInRow != 1 {
		t.Errorf("environment = %+v", env)
	}
	steps, _ := e.db.DeploySteps(context.Background(), bad.DeployID)
	if strings.Join(steps, ",") != "prepare,activate,verify,rollback" {
		t.Errorf("journal = %v", steps)
	}
}

func TestDeployFailedMigrationChangesNothing(t *testing.T) {
	e := newEngineEnv(t)
	e.deploy("v1", true, nil)
	out := e.deploy("v2", true, func(r *Request) { r.Config.Migrate = "echo migrating; exit 1" })
	if out.State != store.DeployFailed || !strings.Contains(out.Reason, "old release stays live") {
		t.Errorf("outcome = %+v", out)
	}
	if e.live() != "v1" {
		t.Errorf("live = %q", e.live())
	}
	if !strings.Contains(e.log.String(), "deploy:prod | migrating") {
		t.Errorf("migration output not in the log:\n%s", e.log.String())
	}
}

func TestDeployFirstReleaseFailingStaysLive(t *testing.T) {
	e := newEngineEnv(t)
	out := e.deploy("v1", false, nil)
	if out.State != store.DeployFailed || !strings.Contains(out.Reason, "no earlier good release") {
		t.Errorf("outcome = %+v", out)
	}
	if env := e.environment(); env.CurrentRelease == "" || env.LastGoodRelease != "" {
		t.Errorf("environment = %+v", env)
	}
}

func TestDeployControls(t *testing.T) {
	ctx := context.Background()
	e := newEngineEnv(t)
	e.deploy("v1", true, nil)

	if err := e.db.Freeze(ctx, "acme/app", "prod", "release day"); err != nil {
		t.Fatal(err)
	}
	if out := e.deploy("v2", true, nil); out.State != store.DeploySkipped || !strings.Contains(out.Reason, "frozen (release day)") {
		t.Errorf("frozen: %+v", out)
	}
	if err := e.db.Unfreeze(ctx, "acme/app", "prod"); err != nil {
		t.Fatal(err)
	}

	// The circuit breaker: three failures pause automatic deploys...
	for range 3 {
		e.deploy("broken", false, nil)
	}
	if out := e.deploy("v3", true, nil); out.State != store.DeploySkipped || !strings.Contains(out.Reason, "paused after 3") {
		t.Errorf("breaker: %+v", out)
	}
	// ...but not a deploy a person asked for.
	if out := e.deploy("v4", true, func(r *Request) { r.Auto = false }); out.State != store.DeploySuccess {
		t.Errorf("manual deploy: %+v", out)
	}

	// An older run never replaces what a newer run deployed.
	out := e.deploy("old", true, func(r *Request) { r.RunID = 1 })
	if out.State != store.DeploySkipped || !strings.Contains(out.Reason, "superseded") || e.live() != "v4" {
		t.Errorf("superseded: %+v, live %q", out, e.live())
	}
}

func TestDeployWaitsForTheLock(t *testing.T) {
	ctx := context.Background()
	e := newEngineEnv(t)
	runID, _ := e.db.CreateRun(ctx, store.NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: "x"}, "test")
	held, err := e.db.StartDeploy(ctx, store.NewDeploy{RunID: runID, Repo: "acme/app", Env: "prod", SHA: "x"})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		_ = e.db.FinishDeploy(ctx, held.ID, store.DeployFailed, "")
	}()
	if out := e.deploy("v1", true, nil); out.State != store.DeploySuccess {
		t.Errorf("after waiting: %+v", out)
	}
	if !strings.Contains(e.log.String(), "waiting for the running deploy") {
		t.Errorf("log:\n%s", e.log.String())
	}
}
