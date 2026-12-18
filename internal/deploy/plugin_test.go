//go:build unix

package deploy

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
)

// fakePlugin keeps each request in <state>/<call>.json and answers
// prepare with a dir.
func fakePlugin(t *testing.T, script string) (*pluginProvider, *bytes.Buffer) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "hero-provider-test")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	log := &bytes.Buffer{}
	c := &config.Deploy{Provider: config.ProviderPlugin, Plugin: &config.Plugin{Name: "test", With: map[string]any{"app": "shop"}}}
	p := newPluginProvider(c, shell{env: []string{"PATH=" + os.Getenv("PATH"), "TOKEN=t"}, out: log}, filepath.Join(t.TempDir(), "state"))
	p.bin = bin
	return p, log
}

func TestPluginProvider(t *testing.T) {
	ctx := context.Background()
	p, log := fakePlugin(t, `cat > "$1.json"
echo "plugin: $1 $HERO_RELEASE $TOKEN" >&2
[ "$1" = prepare ] && echo '{"dir": "/srv/build"}'
exit 0
`)
	r := Release{ID: "00000001-a", SHA: "a", Source: "/checkout"}
	dir, err := p.Prepare(ctx, r)
	if err != nil || dir != "/srv/build" {
		t.Fatalf("Prepare = %q, %v", dir, err)
	}
	if err := p.Activate(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := p.Cleanup(ctx, []string{r.ID}); err != nil {
		t.Fatal(err)
	}
	req, _ := os.ReadFile(filepath.Join(p.state, "prepare.json"))
	want := `{"protocol":1,"call":"prepare","release":{"id":"00000001-a","sha":"a","source":"/checkout"},"state":"` + p.state + `","with":{"app":"shop"}}`
	if strings.TrimSpace(string(req)) != want {
		t.Errorf("request:\n%s\nwant:\n%s", req, want)
	}
	if req, _ := os.ReadFile(filepath.Join(p.state, "cleanup.json")); !strings.Contains(string(req), `"keep":["00000001-a"]`) {
		t.Errorf("cleanup request: %s", req)
	}
	if !strings.Contains(log.String(), "plugin: activate 00000001-a t") {
		t.Errorf("stderr not in the log: %q", log.String())
	}
}

func TestPluginFailures(t *testing.T) {
	ctx := context.Background()
	r := Release{ID: "00000001-a"}
	p, _ := fakePlugin(t, "echo broken >&2; exit 3\n")
	if err := p.Activate(ctx, r); err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("failing plugin: %v", err)
	}
	p, _ = fakePlugin(t, "echo not json\n")
	if _, err := p.Prepare(ctx, r); err == nil || !strings.Contains(err.Error(), "not a JSON answer") {
		t.Errorf("bad answer: %v", err)
	}
	p, _ = fakePlugin(t, "")
	p.bin = "hero-provider-surely-not-installed"
	if err := p.Activate(ctx, r); err == nil {
		t.Error("a missing plugin succeeded")
	}
}
