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

func TestAgentsCommands(t *testing.T) {
	var calls []string
	target := fakeServer(t, withHello(func(_ context.Context, method string, params json.RawMessage, _ func(any) error) (any, error) {
		calls = append(calls, method+" "+string(params))
		switch method {
		case "agents.list":
			return []store.Agent{{Name: "gpu-1", State: "active", Labels: []string{"linux", "gpu"}}}, nil
		case "agents.add":
			return server.AgentAdded{Name: "gpu-1", Labels: []string{"linux", "gpu"}, Token: "gpu-1.tok",
				URL: "https://ci.example.com:7443", Fingerprint: "sha256:abc"}, nil
		case "agents.revoke":
			return map[string]bool{"revoked": true}, nil
		}
		return nil, errcode.New(errcode.UnsupportedRequest, "no")
	}))
	env := map[string]string{"HERO_SERVER": target}

	if code, out, _ := remoteCLI(t, env, "agents"); code != ExitOK || !strings.Contains(out, "linux,gpu") {
		t.Errorf("list: %d %q", code, out)
	}
	code, out, _ := remoteCLI(t, env, "agents", "add", "gpu-1", "--labels", "linux, gpu")
	if code != ExitOK || !strings.Contains(out, "hero agent join https://ci.example.com:7443 gpu-1.tok --fingerprint sha256:abc") {
		t.Errorf("add: %d %q", code, out)
	}
	if code, _, _ := remoteCLI(t, env, "agents", "revoke", "gpu-1"); code != ExitOK {
		t.Errorf("revoke: %d", code)
	}
	if !strings.Contains(strings.Join(calls, "\n"), `agents.add {"name":"gpu-1","labels":["linux","gpu"]}`) {
		t.Errorf("calls:\n%s", strings.Join(calls, "\n"))
	}
	if code, _, _ := remoteCLI(t, env, "agents", "frobnicate"); code == ExitOK {
		t.Error("unknown action accepted")
	}
}

func TestAgentJoinNeedsFingerprint(t *testing.T) {
	if code, _, errOut := remoteCLI(t, nil, "agent", "join", "https://x", "a.b", "--dir", t.TempDir()); code == ExitOK || !strings.Contains(errOut, "fingerprint") {
		t.Errorf("exit %d, %q", code, errOut)
	}
}
