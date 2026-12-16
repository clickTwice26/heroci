package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clickTwice26/heroci/internal/handbook"
)

// connect starts the MCP server with opts and returns a client session.
func connect(t *testing.T, opts Options) *mcp.ClientSession {
	t.Helper()
	if opts.Book == nil {
		book, err := handbook.Load(os.DirFS("../../docs"))
		if err != nil {
			t.Fatal(err)
		}
		opts.Book = book
	}
	ctx := context.Background()
	serverT, clientT := mcp.NewInMemoryTransports()
	if _, err := New(opts).Connect(ctx, serverT, nil); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// call runs a tool and returns its structured result as JSON, or the error
// text when the tool failed.
func call(t *testing.T, s *mcp.ClientSession, tool string, args any) (out map[string]any, errText string) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if res.IsError {
		return nil, res.Content[0].(*mcp.TextContent).Text
	}
	data, _ := json.Marshal(res.StructuredContent)
	_ = json.Unmarshal(data, &out)
	return out, ""
}

func TestDocsTools(t *testing.T) {
	s := connect(t, Options{})
	out, errText := call(t, s, "search_docs", map[string]any{"query": "rollback"})
	if errText != "" || len(out["results"].([]any)) == 0 {
		t.Errorf("search_docs = %v %s", out, errText)
	}
	if out, _ := call(t, s, "get_doc", map[string]any{"slug": "deploy"}); !strings.HasPrefix(out["markdown"].(string), "# ") {
		t.Errorf("get_doc = %v", out)
	}
	if _, errText := call(t, s, "get_doc", map[string]any{"slug": "nope"}); !strings.Contains(errText, "no page") {
		t.Errorf("get_doc of a missing page: %q", errText)
	}
	if out, _ := call(t, s, "explain_error", map[string]any{"code": "HERO-E1003"}); out["Help"] == "" {
		t.Errorf("explain_error = %v", out)
	}
	if out, _ := call(t, s, "get_schema", map[string]any{"name": "server"}); !json.Valid([]byte(out["schema"].(string))) {
		t.Errorf("get_schema = %v", out)
	}
}

func TestConfigTools(t *testing.T) {
	dir := t.TempDir()
	write := func(content string) {
		if err := os.WriteFile(filepath.Join(dir, "hero.yml"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := connect(t, Options{Dir: dir})

	write("version: 1\njobs:\n  test:\n    steps:\n      - run: go test ./...\n")
	if out, _ := call(t, s, "validate_config", map[string]any{}); out["valid"] != true {
		t.Errorf("valid file: %v", out)
	}
	if out, errText := call(t, s, "plan_pipeline", map[string]any{}); len(out["jobs"].([]any)) != 1 {
		t.Errorf("plan = %v %s", out, errText)
	}

	write("version: 1\njobs:\n  test:\n    needs: [nope]\n    steps:\n      - run: x\n")
	out, _ := call(t, s, "validate_config", map[string]any{})
	if out["valid"] == true || len(out["problems"].([]any)) == 0 {
		t.Errorf("invalid file: %v", out)
	}

	if _, errText := call(t, s, "validate_config", map[string]any{"file": "../../etc/passwd"}); !strings.Contains(errText, "inside the project") {
		t.Errorf("escaping path: %q", errText)
	}
}

func TestResourcesAndPrompts(t *testing.T) {
	s := connect(t, Options{})
	res, err := s.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "heroci://docs/deploy"})
	if err != nil || !strings.HasPrefix(res.Contents[0].Text, "# ") {
		t.Errorf("read docs resource: %v", err)
	}
	p, err := s.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "debug_run", Arguments: map[string]string{"run": "7"}})
	if err != nil || !strings.Contains(p.Messages[0].Content.(*mcp.TextContent).Text, "Run 7") {
		t.Errorf("prompt: %v", err)
	}
}

func TestParseTier(t *testing.T) {
	for s, want := range map[string]Tier{"": Read, "read": Read, "operate": Operate, "production": Production} {
		if got, err := ParseTier(s); err != nil || got != want {
			t.Errorf("ParseTier(%q) = %v, %v", s, got, err)
		}
	}
	if _, err := ParseTier("admin"); err == nil {
		t.Error("unknown tier accepted")
	}
}
