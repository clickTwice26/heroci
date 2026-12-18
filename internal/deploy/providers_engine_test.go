//go:build unix

package deploy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/store"
)

// TestEngineRollsBackCompose runs the compose provider through the whole
// engine: a release whose health check fails is replaced by bringing up
// the last good release's saved files.
func TestEngineRollsBackCompose(t *testing.T) {
	e := newEngineEnv(t)
	e.engine.StateDir = t.TempDir()
	bin := filepath.Join(t.TempDir(), "docker")
	live := filepath.Join(t.TempDir(), "live")
	_ = os.WriteFile(bin, []byte("#!/bin/sh\ncase \"$*\" in *' up '*) echo \"$HERO_RELEASE\" > "+live+" ;; esac\n"), 0o700)
	t.Setenv("HERO_CONTAINER_ENGINE", bin)

	compose := func(r *Request) {
		r.Config.Provider = config.ProviderCompose
		r.Config.Files, r.Config.To = nil, ""
		r.Config.Compose = &config.Compose{Project: "shop", Files: []string{"app"}}
	}
	good := e.deploy("v1", true, compose)
	if good.State != store.DeploySuccess {
		t.Fatalf("first deploy = %+v\n%s", good, e.log.String())
	}
	firstLive, _ := os.ReadFile(live)

	bad := e.deploy("v2", false, compose)
	if bad.State != store.DeployRolledBack {
		t.Fatalf("second deploy = %+v\n%s", bad, e.log.String())
	}
	nowLive, _ := os.ReadFile(live)
	if string(nowLive) != string(firstLive) || strings.TrimSpace(string(nowLive)) == "" {
		t.Errorf("live after rollback = %q, want %q", nowLive, firstLive)
	}
	if _, err := os.Stat(filepath.Join(e.engine.StateDir, "acme%2Fapp", "prod")); err != nil {
		t.Errorf("state folder per environment: %v", err)
	}
}
