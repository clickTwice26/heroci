package actions

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/clickTwice26/heroci/internal/container"
)

// testHost runs processes here and keeps the log, the job's env and its
// PATH changes.
type testHost struct {
	mu     sync.Mutex
	log    strings.Builder
	env    map[string]string
	path   []string
	masked []string
}

func (h *testHost) Run(ctx context.Context, p Process) error {
	cmd := exec.CommandContext(ctx, p.Argv[0], p.Argv[1:]...)
	cmd.Dir = p.Dir
	env := map[string]string{"PATH": os.Getenv("PATH"), "HOME": os.Getenv("HOME"), "DOCKER_CONTEXT": os.Getenv("DOCKER_CONTEXT"), "DOCKER_HOST": os.Getenv("DOCKER_HOST")}
	h.mu.Lock()
	maps.Copy(env, h.env)
	if len(h.path) > 0 {
		env["PATH"] = strings.Join(h.path, string(os.PathListSeparator)) + string(os.PathListSeparator) + env["PATH"]
	}
	h.mu.Unlock()
	maps.Copy(env, p.Env)
	for _, k := range slices.Sorted(maps.Keys(env)) {
		cmd.Env = append(cmd.Env, k+"="+env[k])
	}
	cmd.Stdout, cmd.Stderr = p.Output, p.Output
	return cmd.Run()
}

func (h *testHost) Printf(format string, args ...any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fmt.Fprintf(&h.log, format+"\n", args...)
}

func (h *testHost) Output() io.Writer { return writerFunc(h.write) }

func (h *testHost) write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.log.Write(p)
}

func (h *testHost) Mask(v string) { h.masked = append(h.masked, v) }

func (h *testHost) SetEnv(name, value string) {
	if h.env == nil {
		h.env = map[string]string{}
	}
	h.env[name] = value
}

func (h *testHost) AddPath(dir string) { h.path = append([]string{dir}, h.path...) }

func (h *testHost) Engine() (*container.Engine, error) {
	return container.Detect(os.Getenv, "hero-test")
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// newTestRunner makes a Runner on a workspace holding files.
func newTestRunner(t *testing.T, files map[string]string) (*Runner, *testHost) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not installed")
	}
	ws := t.TempDir()
	for name, content := range files {
		p := filepath.Join(ws, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := &testHost{}
	return &Runner{
		Cache: &Cache{Dir: t.TempDir()},
		Host:  h,
		Job: Job{
			Workspace: ws,
			Temp:      t.TempDir(),
			Github:    GithubContext("acme/app", 7, 1, "push", "abc123", "main", false, "build", ws, ""),
		},
	}, h
}
