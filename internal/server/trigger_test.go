//go:build unix

package server

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/workspace"
)

func TestAPITrigger(t *testing.T) {
	src, sha := gitRepo(t, "version: 1\njobs: {}\n")
	e := newAPIEnv(t)
	cfg, err := LoadConfig(writeConfig(t, strings.Replace(minimalServerConfig, "https://github.com/acme/app.git", src, 1), 0o600))
	if err != nil {
		t.Fatal(err)
	}
	e.api.cfg = cfg
	e.api.mirrors = workspace.NewMirrors(filepath.Join(t.TempDir(), "repos"))

	var run store.Run
	if err := e.call(t, "runs.trigger", TriggerParams{Repo: "acme/app", Branch: "main"}, &run); err != nil {
		t.Fatal(err)
	}
	if run.SHA != sha || run.Event != "manual" || run.Ref != "main" || run.State != state.Queued || e.wakes != 1 {
		t.Errorf("run = %+v, wakes %d", run, e.wakes)
	}

	wantCode(t, e.call(t, "runs.trigger", TriggerParams{Repo: "acme/other", Branch: "main"}, nil), errcode.ServerConfig)
	wantCode(t, e.call(t, "runs.trigger", TriggerParams{Repo: "acme/app", Branch: "nope"}, nil), errcode.Usage)
}
