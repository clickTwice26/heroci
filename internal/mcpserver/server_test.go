package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clickTwice26/heroci/internal/artifacts"
	"github.com/clickTwice26/heroci/internal/doctor"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/handbook"
	"github.com/clickTwice26/heroci/internal/rpc"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
)

// fakeServe stands in for hero serve: it answers over the real protocol
// and records what it was asked, and by whom.
type fakeServe struct {
	mu    sync.Mutex
	calls []string // "method actor params"
	log   string
}

func (f *fakeServe) handle(ctx context.Context, method string, params json.RawMessage, send func(any) error) (any, error) {
	f.mu.Lock()
	f.calls = append(f.calls, method+" "+rpc.Actor(ctx)+" "+string(params))
	f.mu.Unlock()
	switch method {
	case "runs.compare":
		return []server.Comparison{{SHA: "abc", Agree: "yes", GitHub: server.ActionsResult{State: "success"}}}, nil
	case "runs.list":
		return []store.Run{{ID: 7, Repo: "acme/app", State: "failed"}}, nil
	case "runs.get":
		var p server.RunID
		_ = json.Unmarshal(params, &p)
		if p.ID != 7 {
			return nil, errcode.New(errcode.RunNotFound, "run %d not found", p.ID)
		}
		return server.RunDetail{Run: store.Run{ID: 7, Repo: "acme/app", State: "failed"}}, nil
	case "runs.logs":
		if err := send(server.LogEvent{Attempt: 1, Text: f.log}); err != nil {
			return nil, err
		}
		return server.LogsResult{Run: store.Run{ID: 7, State: "failed"}}, nil
	case "runs.cancel", "runs.rerun", "runs.trigger":
		return store.Run{ID: 8, State: "queued"}, nil
	case "doctor":
		return []doctor.Check{doctor.Okf("database", "intact")}, nil
	case "approvals.list":
		return []store.Approval{{RunID: 7, Env: "production", State: "pending"}}, nil
	case "artifacts.list":
		return []artifacts.Info{{Job: "build", Paths: []string{"dist/app"}}}, nil
	case "secrets.list":
		return []store.SecretInfo{{Repo: "acme/app", Name: "DB_URL"}}, nil
	case "environments.list":
		return []store.Environment{{Repo: "acme/app", Env: "prod"}}, nil
	case "environments.freeze":
		return store.Environment{Repo: "acme/app", Env: "prod", Frozen: true}, nil
	}
	return nil, errcode.New(errcode.UnsupportedRequest, "unknown %s", method)
}

func (f *fakeServe) connect(ctx context.Context, via string) (*rpc.Client, error) {
	serverSide, clientSide := net.Pipe()
	go func() {
		_ = rpc.Serve(ctx, serverSide, f.handle, slog.New(slog.NewTextHandler(io.Discard, nil)))
		_ = serverSide.Close()
	}()
	c := rpc.NewClient(clientSide)
	c.Via = via
	return c, nil
}

func (f *fakeServe) lastCall() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return ""
	}
	return f.calls[len(f.calls)-1]
}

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

func toolNames(t *testing.T, s *mcp.ClientSession) []string {
	t.Helper()
	res, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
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

func TestTiers(t *testing.T) {
	f := &fakeServe{}
	offline := toolNames(t, connect(t, Options{Allow: Production}))
	read := toolNames(t, connect(t, Options{Connect: f.connect}))
	production := toolNames(t, connect(t, Options{Connect: f.connect, Allow: Production}))

	if slices.Contains(offline, "list_runs") || !slices.Contains(offline, "search_docs") {
		t.Errorf("without a server: %v", offline)
	}
	for _, name := range []string{"cancel_run", "trigger_run", "freeze_environment"} {
		if slices.Contains(read, name) {
			t.Errorf("read tier offers %s", name)
		}
		if !slices.Contains(production, name) {
			t.Errorf("production tier lacks %s", name)
		}
	}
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
	if out, _ := call(t, s, "explain_error", map[string]any{"code": "HERO-E1003"}); out["help"] == "" {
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

func TestRunTools(t *testing.T) {
	f := &fakeServe{log: "building\nok  pkg/a\nFAIL pkg/b: boom\nexit status 1\n"}
	s := connect(t, Options{Connect: f.connect})

	if out, _ := call(t, s, "compare_with_github_actions", map[string]any{"repo": "acme/app"}); len(out["commits"].([]any)) != 1 {
		t.Errorf("compare = %v", out)
	}
	if out, _ := call(t, s, "list_runs", map[string]any{"repo": "acme/app"}); len(out["runs"].([]any)) != 1 {
		t.Errorf("list_runs = %v", out)
	}
	if !strings.Contains(f.lastCall(), "cli/mcp (test-agent)") {
		t.Errorf("request not labelled with the MCP client: %s", f.lastCall())
	}
	out, _ := call(t, s, "get_logs", map[string]any{"id": 7, "grep": "FAIL|exit", "tail": 1})
	if out["log"] != "exit status 1" || out["truncated"] != true {
		t.Errorf("get_logs = %v", out)
	}
	_, errText := call(t, s, "get_run", map[string]any{"id": 99})
	if !strings.Contains(errText, "HERO-E") || !strings.Contains(errText, "How to fix") {
		t.Errorf("error without its fix: %q", errText)
	}
	if out, _ := call(t, s, "list_secret_names", map[string]any{}); len(out["secrets"].([]any)) != 1 {
		t.Errorf("list_secret_names = %v", out)
	}
	if out, _ := call(t, s, "server_doctor", map[string]any{}); len(out["checks"].([]any)) != 1 {
		t.Errorf("server_doctor = %v", out)
	}
	if out, _ := call(t, s, "list_approvals", map[string]any{}); len(out["approvals"].([]any)) != 1 {
		t.Errorf("list_approvals = %v", out)
	}
	if out, _ := call(t, s, "list_artifacts", map[string]any{"id": 7}); len(out["artifacts"].([]any)) != 1 {
		t.Errorf("list_artifacts = %v", out)
	}
	if out, _ := call(t, s, "list_environments", map[string]any{}); len(out["environments"].([]any)) != 1 {
		t.Errorf("list_environments = %v", out)
	}
}

func TestChangesNeedAReasonAndDryRunChangesNothing(t *testing.T) {
	f := &fakeServe{}
	s := connect(t, Options{Connect: f.connect, Allow: Production})

	if _, errText := call(t, s, "cancel_run", map[string]any{"id": 7, "reason": " "}); !strings.Contains(errText, "reason is required") {
		t.Errorf("no reason: %q", errText)
	}
	out, _ := call(t, s, "cancel_run", map[string]any{"id": 7, "reason": "wrong commit", "dry_run": true})
	if out["dry_run"] != true || !strings.Contains(out["would_do"].(string), "cancel run 7") || strings.HasPrefix(f.lastCall(), "runs.cancel") {
		t.Errorf("dry run = %v, last call %s", out, f.lastCall())
	}
	if _, errText := call(t, s, "cancel_run", map[string]any{"id": 7, "reason": "wrong commit"}); errText != "" {
		t.Fatal(errText)
	}
	if last := f.lastCall(); !strings.HasPrefix(last, "runs.cancel cli/mcp (test-agent)") || !strings.Contains(last, `"reason":"wrong commit"`) {
		t.Errorf("cancel sent %s", last)
	}
	if out, _ := call(t, s, "freeze_environment", map[string]any{"repo": "acme/app", "env": "prod", "reason": "incident"}); out["environment"].(map[string]any)["frozen"] != true {
		t.Errorf("freeze = %v", out)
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

func TestConvertGitHubActions(t *testing.T) {
	dir := t.TempDir()
	wf := filepath.Join(dir, ".github", "workflows")
	if err := os.MkdirAll(wf, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wf, "ci.yml"), []byte("on: push\njobs:\n  test:\n    steps:\n      - uses: actions/checkout@v4\n      - run: make test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := connect(t, Options{Dir: dir})

	out, errText := call(t, s, "convert_github_actions", map[string]any{})
	if errText != "" || !strings.Contains(out["yaml"].(string), "make test") || !strings.Contains(out["summary"].(string), "0 need a person") {
		t.Errorf("from the project: %v %s", out, errText)
	}
	out, errText = call(t, s, "convert_github_actions", map[string]any{
		"workflows": []map[string]string{{"name": "x.yml", "content": "on: push\njobs:\n  a:\n    steps: [{uses: actions/download-artifact@v4}]\n"}},
	})
	if errText != "" || !strings.Contains(out["summary"].(string), "1 need a person") {
		t.Errorf("given content: %v %s", out, errText)
	}
	if _, errText := call(t, s, "convert_github_actions", map[string]any{"only": []string{"nope.yml"}}); !strings.Contains(errText, "HERO-E1401") {
		t.Errorf("missing file: %q", errText)
	}
	if _, err := os.Stat(filepath.Join(dir, "hero.yml")); err == nil {
		t.Error("the tool wrote hero.yml")
	}
}
