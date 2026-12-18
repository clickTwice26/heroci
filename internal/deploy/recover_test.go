//go:build unix

package deploy

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/store"
)

// crashedDeploy starts a deploy and journals steps, as if heroci then died.
func (e *engineEnv) crashedDeploy(release Release, steps ...string) store.Deploy {
	e.t.Helper()
	ctx := context.Background()
	settings, _ := json.Marshal(e.settings())
	runID, _ := e.db.CreateRun(ctx, store.NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: release.SHA}, "test")
	d, err := e.db.StartDeploy(ctx, store.NewDeploy{RunID: runID, Repo: "acme/app", Env: "prod", SHA: release.SHA, Config: string(settings)})
	if err != nil {
		e.t.Fatal(err)
	}
	for _, s := range steps {
		if err := e.db.DeployStep(ctx, d.ID, s); err != nil {
			e.t.Fatal(err)
		}
		if s == stepActivate { // it went live before the crash
			p := newProvider(e.settings(), shell{env: e.engine.Env, out: io.Discard}, "")
			release.ID = d.Release
			if _, err := p.Prepare(ctx, release); err != nil {
				e.t.Fatal(err)
			}
			if err := p.Activate(ctx, release); err != nil {
				e.t.Fatal(err)
			}
		}
	}
	return d
}

func TestRecoverRollsBackWhatWentLive(t *testing.T) {
	ctx := context.Background()
	e := newEngineEnv(t)
	e.deploy("v1", true, nil)
	crashed := e.crashedDeploy(Release{SHA: "sha-v2", Source: repoWith(t, map[string]string{"app": "v2", "healthy": ""})}, stepPrepare, stepActivate)
	if e.live() != "v2" {
		t.Fatalf("setup: live = %q", e.live())
	}

	if err := e.engine.Recover(ctx, io.Discard, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	d, _ := e.db.Deploy(ctx, crashed.ID)
	if d.State != store.DeployRolledBack || e.live() != "v1" {
		t.Errorf("deploy = %+v, live %q", d, e.live())
	}
	// The lock is free again.
	if out := e.deploy("v3", true, nil); out.State != store.DeploySuccess {
		t.Errorf("deploy after recovery: %+v", out)
	}
}

func TestRecoverBeforeActivateChangesNothing(t *testing.T) {
	ctx := context.Background()
	e := newEngineEnv(t)
	e.deploy("v1", true, nil)
	crashed := e.crashedDeploy(Release{SHA: "sha-v2"}, stepPrepare, stepMigrate)

	if err := e.engine.Recover(ctx, io.Discard, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	d, _ := e.db.Deploy(ctx, crashed.ID)
	if d.State != store.DeployFailed || !strings.Contains(d.Error, "nothing was changed") || e.live() != "v1" {
		t.Errorf("deploy = %+v, live %q", d, e.live())
	}
}
