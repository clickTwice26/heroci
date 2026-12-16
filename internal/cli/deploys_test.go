//go:build unix

package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
)

func TestDeployCommands(t *testing.T) {
	var frozen server.EnvParams
	target := fakeServer(t, withHello(func(_ context.Context, method string, params json.RawMessage, _ func(any) error) (any, error) {
		switch method {
		case "deploys.list":
			return []store.Deploy{{ID: 3, Env: "production", State: store.DeployRolledBack, Repo: "acme/app", SHA: "abcdef12", RunID: 9, Error: "health check failed"}}, nil
		case "environments.list":
			return []store.Environment{
				{Repo: "acme/app", Env: "production", CurrentRelease: "00000002-a", LastGoodRelease: "00000002-a"},
				{Repo: "acme/app", Env: "staging", Frozen: true, FrozenReason: "demo"},
			}, nil
		case "environments.freeze", "environments.unfreeze":
			_ = json.Unmarshal(params, &frozen)
			return store.Environment{Repo: frozen.Repo, Env: frozen.Env, Frozen: method == "environments.freeze"}, nil
		}
		return nil, errcode.New(errcode.UnsupportedRequest, "no")
	}))
	env := map[string]string{"HERO_SERVER": target}

	_, out, _ := remoteCLI(t, env, "deploys")
	for _, want := range []string{"DEPLOY", "production", "rolled_back", "abcdef1", "health check failed"} {
		if !strings.Contains(out, want) {
			t.Errorf("deploys output lacks %q:\n%s", want, out)
		}
	}
	_, out, _ = remoteCLI(t, env, "envs")
	if !strings.Contains(out, "00000002-a") || !strings.Contains(out, "frozen: demo") {
		t.Errorf("envs output:\n%s", out)
	}

	code, out, errOut := remoteCLI(t, env, "freeze", "production", "--repo", "acme/app", "--reason", "incident 7")
	if code != ExitOK || !strings.Contains(out, "is frozen") || frozen.Reason != "incident 7" {
		t.Errorf("freeze: exit %d, %q, %s, params %+v", code, out, errOut, frozen)
	}
	if code, out, _ := remoteCLI(t, env, "unfreeze", "production", "--repo", "acme/app"); code != ExitOK || !strings.Contains(out, "accepts deploys again") {
		t.Errorf("unfreeze: exit %d, %q", code, out)
	}
	if code, _, _ := remoteCLI(t, env, "freeze", "production"); code != ExitUsage {
		t.Errorf("freeze without a repository outside a checkout: exit %d", code)
	}
}

func TestEnvStatus(t *testing.T) {
	broken := store.Environment{CurrentRelease: "00000003-b", LastGoodRelease: "00000002-a"}
	if got := envStatus(broken); !strings.Contains(got, "FAILED") {
		t.Errorf("status = %q", got)
	}
}
