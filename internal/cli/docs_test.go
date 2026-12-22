package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/handbook"
)

func docsCLI(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	app := &App{Version: "test", Stdout: &out, Stderr: &out}
	code := app.Run(context.Background(), append([]string{"docs"}, args...))
	return code, out.String()
}

func TestDocsInTheTerminal(t *testing.T) {
	if code, out := docsCLI(t, "--print", "list"); code != 0 || !strings.Contains(out, "cli-reference") || !strings.Contains(out, "errors") {
		t.Errorf("list: %d\n%s", code, out)
	}
	if code, out := docsCLI(t, "--print", "deploy"); code != 0 || !strings.HasPrefix(out, "# Deploys") {
		t.Errorf("print: %d\n%s", code, out)
	}
	if code, _ := docsCLI(t, "--print", "nope"); code != ExitUsage {
		t.Errorf("missing page: %d", code)
	}
	code, out := docsCLI(t, "--search", "rollback health", "--json")
	var results []handbook.Result
	if err := json.Unmarshal([]byte(out), &results); code != 0 || err != nil || len(results) == 0 || results[0].Slug != "deploy" {
		t.Errorf("search: %d %v\n%s", code, err, out)
	}
}

func TestDocsServer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	out := &syncBuffer{}
	app := &App{Version: "test", Stdout: out, Stderr: out}
	done := make(chan int)
	go func() { done <- app.Run(ctx, []string{"docs", "--port", "0", "--no-open"}) }()

	var url string
	for deadline := time.Now().Add(5 * time.Second); url == ""; {
		if _, rest, ok := strings.Cut(out.String(), "docs at "); ok {
			url, _, _ = strings.Cut(rest, " ")
		} else if time.Now().After(deadline) {
			t.Fatalf("no URL printed: %s", out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	resp, err := http.Get(url + "docs/cli-reference")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `id="hero-deploys"`) {
		t.Errorf("reference page: %d", resp.StatusCode)
	}
	cancel()
	if code := <-done; code != ExitOK {
		t.Errorf("exit %d", code)
	}
}

// syncBuffer is written by the server goroutine while the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestDocsDashboardNeedsAServer(t *testing.T) {
	if code, _, errOut := remoteCLI(t, nil, "docs", "--dashboard", "--no-open"); code != ExitUsage || !strings.Contains(errOut, "HERO_SERVER") {
		t.Errorf("exit %d, %s", code, errOut)
	}
}
