package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

// TestMCPCommand talks MCP to hero mcp over its stdin and stdout, as an
// agent's client would.
func TestMCPCommand(t *testing.T) {
	requests := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"explain_error","arguments":{"code":"HERO-E1001"}}}`,
	}, "\n") + "\n"
	stdinR, stdinW := io.Pipe()
	var stdout, stderr syncBuffer
	app := &App{Version: "test", Dir: t.TempDir(), Stdin: stdinR, Stdout: &stdout, Stderr: &stderr}

	done := make(chan int)
	go func() { done <- app.Run(context.Background(), []string{"mcp"}) }()
	_, _ = io.WriteString(stdinW, requests)
	deadline := time.Now().Add(10 * time.Second)
	for strings.Count(stdout.String(), "\n") < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	_ = stdinW.Close()
	if code := <-done; code != 0 {
		t.Errorf("exit %d: %s", code, stderr.String())
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	var reply struct {
		ID     int `json:"id"`
		Result struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &reply); err != nil || reply.ID != 2 || reply.Result.IsError {
		t.Errorf("tool call reply = %s (%v)", lines[len(lines)-1], err)
	}
	if !strings.Contains(stderr.String(), "docs and config tools only") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestMCPRejectsUnknownTier(t *testing.T) {
	var out bytes.Buffer
	app := &App{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &out}
	if code := app.Run(context.Background(), []string{"mcp", "--tier", "root"}); code != ExitUsage {
		t.Errorf("exit %d", code)
	}
}
