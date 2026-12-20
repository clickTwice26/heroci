package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
)

var canary = []Backend{{"blue", "127.0.0.1:8081", 90}, {"green", "127.0.0.1:8082", 10}}

// fakeCaddy serves one handler under /id/web, as Caddy's admin API does.
type fakeCaddy struct {
	mu      sync.Mutex
	handler map[string]any
}

func (f *fakeCaddy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path != "/id/web" {
		http.Error(w, `{"error":"unknown object ID"}`, http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodGet:
		_ = json.NewEncoder(w).Encode(f.handler)
	case http.MethodPatch:
		body, _ := io.ReadAll(r.Body)
		f.handler = nil
		_ = json.Unmarshal(body, &f.handler)
	}
}

func TestCaddy(t *testing.T) {
	fake := &fakeCaddy{handler: map[string]any{"handler": "reverse_proxy", "@id": "web",
		"upstreams": []any{map[string]any{"dial": "127.0.0.1:8081"}}, "headers": map[string]any{"request": "kept"}}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	r, _ := New(&config.Proxy{Type: config.ProxyCaddy, Admin: srv.URL, ID: "web"}, nil, nil)

	if err := r.Route(context.Background(), canary); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(fake.handler)
	for _, want := range []string{
		`"upstreams":[{"dial":"127.0.0.1:8081"},{"dial":"127.0.0.1:8082"}]`,
		`"selection_policy":{"policy":"weighted_round_robin","weights":[90,10]}`,
		`"headers":{"request":"kept"}`,
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("handler has no %s:\n%s", want, got)
		}
	}

	if err := r.Route(context.Background(), []Backend{{"blue", "127.0.0.1:8081", 0}, {"green", "127.0.0.1:8082", 100}}); err != nil {
		t.Fatal(err)
	}
	got, _ = json.Marshal(fake.handler)
	if !strings.Contains(string(got), `"upstreams":[{"dial":"127.0.0.1:8082"}]`) || !strings.Contains(string(got), `"policy":"first"`) {
		t.Errorf("after the switch:\n%s", got)
	}

	bad, _ := New(&config.Proxy{Type: config.ProxyCaddy, Admin: srv.URL, ID: "nope"}, nil, nil)
	if err := bad.Route(context.Background(), canary); err == nil || !strings.Contains(err.Error(), "unknown object ID") {
		t.Errorf("unknown id: %v", err)
	}
}

func TestFileRouters(t *testing.T) {
	for _, tt := range []struct {
		proxy string
		want  []string
	}{
		{config.ProxyNginx, []string{"upstream web {", "server 127.0.0.1:8081 weight=90; # blue", "server 127.0.0.1:8082 weight=10; # green"}},
		{config.ProxyHAProxy, []string{"backend web", "server blue 127.0.0.1:8081 weight 90 check", "server green 127.0.0.1:8082 weight 10 check"}},
		{config.ProxyTraefik, []string{"    web:\n      weighted:", "- name: web-green\n            weight: 10", "    web-blue:\n      loadBalancer:\n        servers:\n          - url: http://127.0.0.1:8081"}},
	} {
		file := filepath.Join(t.TempDir(), "hero-web.conf")
		var ran []string
		run := func(_ context.Context, cmd string) error { ran = append(ran, cmd); return nil }
		r, _ := New(&config.Proxy{Type: tt.proxy, File: file, Name: "web", Check: "check-it", Reload: "reload-it"}, run, nil)
		if err := r.Route(context.Background(), canary); err != nil {
			t.Fatalf("%s: %v", tt.proxy, err)
		}
		data, _ := os.ReadFile(file)
		for _, want := range tt.want {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s file has no %q:\n%s", tt.proxy, want, data)
			}
		}
		if tt.proxy != config.ProxyTraefik && strings.Join(ran, ",") != "check-it,reload-it" {
			t.Errorf("%s ran %v", tt.proxy, ran)
		}
	}
}

// A failed check or reload puts the old file back.
func TestFileRouterRestores(t *testing.T) {
	file := filepath.Join(t.TempDir(), "hero-web.conf")
	ok := true
	run := func(_ context.Context, cmd string) error {
		if !ok && cmd == "nginx -t" {
			return errors.New("emerg: bad config")
		}
		return nil
	}
	r, _ := New(&config.Proxy{Type: config.ProxyNginx, File: file, Name: "web", Check: "nginx -t", Reload: "nginx -s reload"}, run, nil)
	if err := r.Route(context.Background(), canary[:1]); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(file)
	ok = false
	if err := r.Route(context.Background(), canary); err == nil || !strings.Contains(err.Error(), "bad config") {
		t.Fatalf("Route = %v", err)
	}
	after, _ := os.ReadFile(file)
	if string(after) != string(before) {
		t.Errorf("old file not restored:\n%s", after)
	}

	// With no earlier file, a failure removes the new one.
	fresh := filepath.Join(t.TempDir(), "new.conf")
	r, _ = New(&config.Proxy{Type: config.ProxyNginx, File: fresh, Name: "web", Check: "nginx -t", Reload: "x"}, run, nil)
	_ = r.Route(context.Background(), canary)
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Errorf("failed first file left behind: %v", err)
	}
	if err := r.Route(context.Background(), []Backend{{"blue", "a:1", 0}}); err == nil {
		t.Error("routing to no backend succeeded")
	}
}
