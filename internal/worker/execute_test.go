//go:build unix

package worker

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/workspace"
)

// env is a test server: a source repository, a database and worker deps.
type env struct {
	t    *testing.T
	src  string // the "GitHub" repository
	deps Deps
}

func newEnv(t *testing.T) *env {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	data := t.TempDir()
	db, err := store.Open(context.Background(), filepath.Join(data, "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	e := &env{t: t, src: t.TempDir()}
	e.git("init", "-q", "-b", "main")
	e.deps = Deps{
		DB:      db,
		Mirrors: workspace.NewMirrors(filepath.Join(data, "repos")),
		CloneURL: func(repo string) (string, bool) {
			return e.src, repo == "acme/app"
		},
		WorkDir: filepath.Join(data, "work"),
		LogDir:  filepath.Join(data, "logs"),
		Grace:   200 * time.Millisecond,
	}
	return e
}

func (e *env) git(args ...string) string {
	e.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	cmd.Dir = e.src
	out, err := cmd.CombinedOutput()
	if err != nil {
		e.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes hero.yml to the source repository and returns the commit SHA.
func (e *env) commit(heroYML string) string {
	e.t.Helper()
	if err := os.WriteFile(filepath.Join(e.src, "hero.yml"), []byte(heroYML), 0o600); err != nil {
		e.t.Fatal(err)
	}
	e.git("add", "hero.yml")
	e.git("commit", "-q", "-m", "update")
	return e.git("rev-parse", "HEAD")
}

// queue creates a push run for sha and claims it, as a worker would.
func (e *env) queue(repo, sha string) store.Run {
	e.t.Helper()
	ctx := context.Background()
	if _, err := e.deps.DB.CreateRun(ctx, store.NewRun{Repo: repo, Event: "push", Ref: "main", SHA: sha}, "test"); err != nil {
		e.t.Fatal(err)
	}
	run, ok, err := e.deps.DB.ClaimNextRun(ctx, "test")
	if err != nil || !ok {
		e.t.Fatalf("claim: %v %v", ok, err)
	}
	return run
}

const passing = `version: 1
on: { push: { branches: [main] } }
jobs:
  test:
    steps:
      - run: echo "built $HERO_SHORT_SHA"; test -z "$SECRET_FROM_DAEMON"
`

func TestExecute(t *testing.T) {
	t.Setenv("SECRET_FROM_DAEMON", "must not leak into builds")
	tests := []struct {
		name    string
		heroYML string
		repo    string
		want    state.Run
		reason  string
	}{
		{"passing pipeline", passing, "acme/app", state.Success, ""},
		{"failing job", strings.Replace(passing, `test -z`, `test -n`, 1), "acme/app", state.Failed, "failed jobs: test"},
		{"branch not triggered", strings.Replace(passing, "[main]", "[release]", 1), "acme/app", state.Skipped, "does not match"},
		{"invalid hero.yml", "version: 9\n", "acme/app", state.Failed, "must be 1"},
		{"unknown repository", passing, "acme/other", state.Failed, "not configured"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			run := e.queue(tt.repo, e.commit(tt.heroYML))

			got := e.deps.execute(context.Background(), run)
			if got.state != tt.want || !strings.Contains(got.reason, tt.reason) {
				t.Errorf("outcome = %+v, want %s (%q)", got, tt.want, tt.reason)
			}
			entries, _ := os.ReadDir(e.deps.WorkDir)
			if len(entries) != 0 {
				t.Errorf("worktree left behind: %v", entries)
			}
		})
	}
}

func TestExecuteWritesLog(t *testing.T) {
	e := newEnv(t)
	sha := e.commit(passing)
	run := e.queue("acme/app", sha)
	if got := e.deps.execute(context.Background(), run); got.state != state.Success {
		t.Fatalf("outcome = %+v", got)
	}
	log, err := os.ReadFile(LogPath(e.deps.LogDir, run.ID, run.Attempt))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "test | built "+sha[:7]) {
		t.Errorf("log does not show the build output:\n%s", log)
	}
}

func TestExecuteCancelledIsInterrupted(t *testing.T) {
	e := newEnv(t)
	run := e.queue("acme/app", e.commit(strings.Replace(passing, `echo "built $HERO_SHORT_SHA"`, "sleep 30", 1)))

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(500*time.Millisecond, cancel)
	if got := e.deps.execute(ctx, run); got.state != state.Interrupted {
		t.Errorf("outcome = %+v, want interrupted", got)
	}
}

func TestExecuteManualInputs(t *testing.T) {
	const withInputs = `version: 1
on: { manual: { inputs: { level: { default: quick, options: [quick, full] } } } }
jobs:
  test:
    steps:
      - run: test "$HERO_INPUT_LEVEL" = full
`
	e := newEnv(t)
	sha := e.commit(withInputs)
	for _, tt := range []struct {
		inputs store.Inputs
		want   state.Run
		reason string
	}{
		{store.Inputs{"level": "full"}, state.Success, ""},
		{nil, state.Failed, "failed jobs"}, // default "quick" fails the step
		{store.Inputs{"level": "huge"}, state.Failed, "not one of"},
	} {
		run := e.queue("acme/app", sha)
		run.Event, run.Inputs = "manual", tt.inputs
		if got := e.deps.execute(context.Background(), run); got.state != tt.want || !strings.Contains(got.reason, tt.reason) {
			t.Errorf("inputs %v: outcome = %+v, want %s (%q)", tt.inputs, got, tt.want, tt.reason)
		}
	}
}
