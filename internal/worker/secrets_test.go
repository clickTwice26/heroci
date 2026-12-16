//go:build unix

package worker

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/state"
)

func TestRunsGetTheirSecretsMasked(t *testing.T) {
	e := newEnv(t)
	var asked []string
	e.deps.Secrets = func(_ context.Context, repo string, names []string) (map[string]string, error) {
		asked = names
		return map[string]string{"DB_URL": "postgres://u:hunter22@db/app"}, nil
	}
	run := e.queue("acme/app", e.commit(`version: 1
on: { push: {} }
jobs:
  test:
    secrets: [DB_URL]
    steps:
      - run: echo "connecting to $DB_URL"; test -n "$DB_URL"
`))
	if got := e.deps.execute(context.Background(), run); got.state != state.Success {
		t.Fatalf("outcome = %+v", got)
	}
	if !slices.Equal(asked, []string{"DB_URL"}) {
		t.Errorf("asked for %v", asked)
	}
	log, _ := os.ReadFile(LogPath(e.deps.LogDir, run.ID, run.Attempt))
	if strings.Contains(string(log), "hunter22") || !strings.Contains(string(log), "connecting to ***") {
		t.Errorf("log:\n%s", log)
	}
}

func TestMissingSecretFailsTheRun(t *testing.T) {
	e := newEnv(t)
	e.deps.Secrets = func(context.Context, string, []string) (map[string]string, error) {
		return map[string]string{}, nil
	}
	run := e.queue("acme/app", e.commit("version: 1\non: { push: {} }\njobs:\n  test:\n    secrets: [NOPE]\n    steps: [{run: 'echo ran'}]\n"))
	if got := e.deps.execute(context.Background(), run); got.state != state.Failed {
		t.Errorf("outcome = %+v", got)
	}
	log, _ := os.ReadFile(LogPath(e.deps.LogDir, run.ID, run.Attempt))
	if !strings.Contains(string(log), "HERO-E6002") && !strings.Contains(string(log), "secrets not set: NOPE") {
		t.Errorf("log does not say which secret is missing:\n%s", log)
	}
}

func TestMissingSecrets(t *testing.T) {
	if got := missingSecrets([]string{"A", "B"}, map[string]string{"A": "x"}); !slices.Equal(got, []string{"B"}) {
		t.Errorf("got %v", got)
	}
}
