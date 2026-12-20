//go:build unix

package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
)

// fakeAWS is an aws command that keeps one service and its task
// definitions in dir. While dir/breaker exists, rollouts are undone as by
// the ECS deployment circuit breaker.
func fakeAWS(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "aws")
	script := `#!/bin/sh
cd ` + dir + `
echo "$*" >> calls
case "$2" in
  describe-services) cat live ;;
  describe-task-definition) cat "$4.json" ;;
  register-task-definition)
    test ! -e refuse || exit 1
    n=$(($(cat count) + 1)); echo $n > count
    cp "${4#file://}" "td-$n.json"; echo "td-$n" ;;
  update-service) cp live old; echo "$8" > live ;;
  wait) if test -e breaker; then cp old live; fi ;;
esac
`
	for name, content := range map[string]string{
		"aws": script, "live": "td-1\n", "count": "1\n",
		"td-1.json": `{"taskDefinitionArn":"td-1","revision":1,"status":"ACTIVE","family":"web","cpu":"256",
			"containerDefinitions":[{"name":"web","image":"web:old","memory":512},{"name":"logs","image":"logs:1"}]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return bin
}

func TestECSProvider(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	c := &config.Deploy{Provider: config.ProviderECS, ECS: &config.ECS{Cluster: "prod", Service: "web", Container: "web",
		Region: "eu-west-1", Image: "acme/web:${HERO_SHA}"}}
	p := newECSProvider(c, shell{env: os.Environ(), out: &bytes.Buffer{}}, filepath.Join(t.TempDir(), "state"), 2)
	p.bin = fakeAWS(t, dir)
	live := func() string {
		data, _ := os.ReadFile(filepath.Join(dir, "live"))
		return strings.TrimSpace(string(data))
	}

	r1 := Release{ID: "00000001-a", SHA: "aaa", Source: t.TempDir()}
	r2 := Release{ID: "00000002-b", SHA: "bbb", Source: r1.Source}
	for _, r := range []Release{r1, r2} {
		for range 2 { // twice, as after a crash
			if _, err := p.Prepare(ctx, r); err != nil {
				t.Fatal(err)
			}
		}
		if err := p.Activate(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if live() != "td-3" {
		t.Errorf("live = %s, want td-3: one task definition per release", live())
	}
	if left, _ := filepath.Glob(filepath.Join(p.state, "*", "input.json")); len(left) > 0 {
		t.Errorf("a task definition, which may hold secrets, was left in %v", left)
	}
	if err := p.Rollback(ctx, r1); err != nil {
		t.Fatal(err)
	}
	if live() != "td-2" {
		t.Errorf("live after rollback = %s, want td-2", live())
	}

	if err := os.WriteFile(filepath.Join(dir, "breaker"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.Activate(ctx, r2); err == nil || !strings.Contains(err.Error(), "went back to td-2") {
		t.Errorf("a rollout ECS undid: err = %v", err)
	}
}

func TestECSServiceMissing(t *testing.T) {
	dir := t.TempDir()
	p := newECSProvider(&config.Deploy{ECS: &config.ECS{Cluster: "prod", Service: "web"}}, shell{}, t.TempDir(), 2)
	p.bin = fakeAWS(t, dir)
	_ = os.WriteFile(filepath.Join(dir, "live"), []byte("None\n"), 0o600)
	if _, err := p.Prepare(context.Background(), Release{ID: "1"}); err == nil || !strings.Contains(err.Error(), "create it first") {
		t.Errorf("err = %v", err)
	}
}

// The file given to the aws command may hold secrets: it goes away also
// when the command fails.
func TestECSFailedRegisterLeavesNoFile(t *testing.T) {
	dir := t.TempDir()
	p := newECSProvider(&config.Deploy{ECS: &config.ECS{Cluster: "prod", Service: "web", Container: "web"}},
		shell{env: os.Environ()}, filepath.Join(t.TempDir(), "state"), 2)
	p.bin = fakeAWS(t, dir)
	_ = os.WriteFile(filepath.Join(dir, "refuse"), nil, 0o600)
	if _, err := p.Prepare(context.Background(), Release{ID: "1"}); err == nil {
		t.Fatal("Prepare worked")
	}
	if left, _ := filepath.Glob(filepath.Join(p.state, "*", "input.json")); len(left) > 0 {
		t.Errorf("left %v", left)
	}
}

func TestWithImage(t *testing.T) {
	two := `{"family":"web","revision":7,"registeredAt":1.5,"newField":{"n":12345678901234567890},
		"containerDefinitions":[{"name":"web","image":"old","x":1},{"name":"logs","image":"logs:1"}]}`
	out, err := withImage([]byte(two), "web", "web:new")
	if err != nil {
		t.Fatal(err)
	}
	want := `{"containerDefinitions":[{"image":"web:new","name":"web","x":1},{"image":"logs:1","name":"logs"}],"family":"web","newField":{"n":12345678901234567890}}`
	if string(out) != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}
	if !json.Valid(out) {
		t.Error("not JSON")
	}

	for name, tt := range map[string]struct{ definition, container, want string }{
		"which container": {two, "", "has 2 containers"},
		"no such one":     {two, "api", `no container "api"`},
		"not JSON":        {"oops", "web", "read the task definition"},
	} {
		if _, err := withImage([]byte(tt.definition), tt.container, "i"); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tt.want)
		}
	}
}
