//go:build unix

package cli

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/state"
)

func TestRunRemote(t *testing.T) {
	var got server.TriggerParams
	target := fakeServer(t, withHello(func(_ context.Context, method string, params json.RawMessage, send func(any) error) (any, error) {
		run := sampleRun
		run.ID, run.Event = 50, "manual"
		switch method {
		case "runs.trigger":
			_ = json.Unmarshal(params, &got)
			run.State = state.Queued
			return run, nil
		case "runs.logs":
			_ = send(server.LogEvent{Attempt: 1, Text: "build | done\n"})
			run.State = state.Success
			return server.LogsResult{Run: run}, nil
		}
		return nil, errcode.New(errcode.UnsupportedRequest, "no")
	}))
	env := map[string]string{"HERO_SERVER": target}

	code, out, errOut := remoteCLI(t, env, "run", "--remote", "--repo", "acme/app", "--branch", "release/1.0", "--input", "level=full")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !reflect.DeepEqual(got, server.TriggerParams{Repo: "acme/app", Branch: "release/1.0", Inputs: map[string]string{"level": "full"}}) {
		t.Errorf("trigger params = %+v", got)
	}
	if out != "build | done\n" || !strings.Contains(errOut, "queued run 50") {
		t.Errorf("stdout %q, stderr %q", out, errOut)
	}

	// Outside a git checkout, repo and branch must be given.
	if code, _, errOut := remoteCLI(t, env, "run", "--remote"); code != ExitUsage || !strings.Contains(errOut, "--repo") {
		t.Errorf("without repo: exit %d, %s", code, errOut)
	}
	if code, _, _ := remoteCLI(t, env, "run", "--remote", "--repo", "a/b", "--branch", "main", "test"); code != ExitUsage {
		t.Errorf("with job names: exit %d", code)
	}
}
