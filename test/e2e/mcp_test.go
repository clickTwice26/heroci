//go:build unix

package e2e

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clickTwice26/heroci/internal/store"
)

// TestAgentOperatesServer is an AI agent's view: an MCP client starts
// hero mcp, triggers a run, reads its log, and the server's audit trail
// names the agent and its reason.
func TestAgentOperatesServer(t *testing.T) {
	w := newWorld(t)
	w.serve()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.Command(heroBinary, "mcp", "--tier", "operate")
	cmd.Dir, cmd.Env = w.dir, w.env
	client := mcp.NewClient(&mcp.Implementation{Name: "e2e-agent", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	call := func(tool string, args map[string]any, out any) {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", tool, err, res)
		}
		data, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatal(err)
		}
	}

	var triggered struct{ Run store.Run }
	call("trigger_run", map[string]any{"repo": "acme/app", "branch": "main", "reason": "check the fix"}, &triggered)

	var logs struct {
		Run store.Run
		Log string
	}
	deadline := time.Now().Add(30 * time.Second)
	for !logs.Run.State.Final() && time.Now().Before(deadline) {
		call("get_logs", map[string]any{"id": triggered.Run.ID, "grep": "hello"}, &logs)
		time.Sleep(100 * time.Millisecond)
	}
	if !strings.Contains(logs.Log, "build | hello from the server") || strings.Contains(logs.Log, "\n\n") {
		t.Errorf("log = %q (run %+v)", logs.Log, logs.Run)
	}

	_, out, _ := w.hero("status", "1")
	if !strings.Contains(out, "cli/mcp (e2e-agent)") || !strings.Contains(out, "check the fix") {
		t.Errorf("audit trail does not name the agent and its reason:\n%s", out)
	}
}
