package worker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

func TestPushPaths(t *testing.T) {
	const heroYML = `version: 1
on: { push: { branches: [main], paths: ["src/**"] } }
jobs:
  test:
    steps: [{run: "true"}]
`
	e := newEnv(t)
	before := e.commit(heroYML)
	write := func(name string) string {
		path := filepath.Join(e.src, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		e.git("add", name)
		e.git("commit", "-q", "-m", name)
		return e.git("rev-parse", "HEAD")
	}
	docs := write("README.md")
	code := write("src/main.go")

	tests := []struct {
		name        string
		before, sha string
		want        state.Run
		reason      string
	}{
		{"only docs changed", before, docs, state.Skipped, "match on.push.paths"},
		{"code changed", docs, code, state.Success, ""},
		{"code among the changes", before, code, state.Success, ""},
		{"new branch", strings.Repeat("0", 40), docs, state.Success, ""},
		{"unknown previous commit", strings.Repeat("1", 40), docs, state.Success, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			if _, err := e.deps.DB.CreateRun(ctx, store.NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: tt.sha, Before: tt.before}, "test"); err != nil {
				t.Fatal(err)
			}
			run, _, err := e.deps.DB.ClaimNextRun(ctx, "test")
			if err != nil {
				t.Fatal(err)
			}
			got := e.deps.execute(ctx, run)
			if got.state != tt.want || !strings.Contains(got.reason, tt.reason) {
				t.Errorf("outcome = %+v, want %s (%q)", got, tt.want, tt.reason)
			}
		})
	}
}
