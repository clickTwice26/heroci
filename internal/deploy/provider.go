package deploy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/runner"
)

// Release is one deployable version of the app.
type Release struct {
	ID     string // unique and sortable, e.g. "00000042-abc1234"
	SHA    string
	Source string // checkout of the repository at SHA; empty when rolling back
}

// Provider does the provider-specific part of a deploy. Every method must
// be idempotent: after a crash, a step may run again.
type Provider interface {
	// Prepare makes r ready to go live without changing what users see,
	// and returns the directory to run the migration command in.
	Prepare(ctx context.Context, r Release) (dir string, err error)
	// Activate makes r the live release.
	Activate(ctx context.Context, r Release) error
	// Rollback makes an earlier release live again.
	Rollback(ctx context.Context, to Release) error
	// Cleanup removes old releases, but never those in keep.
	Cleanup(ctx context.Context, keep []string) error
}

// maxCommand bounds a single deploy command. The deploy's own timeout,
// carried by ctx, is usually shorter.
const maxCommand = 2 * time.Hour

// shell runs deploy commands (migrate, restart, scripts).
type shell struct {
	env []string  // complete environment
	out io.Writer // the run's log
}

// exec runs a program with arguments, no shell: values from hero.yml
// never need quoting.
func (s shell) exec(ctx context.Context, dir string, argv ...string) error {
	return s.execWith(ctx, nil, dir, nil, argv...)
}

// execWith is exec with stdin and more environment variables.
func (s shell) execWith(ctx context.Context, stdin io.Reader, dir string, extraEnv []string, argv ...string) error {
	return runner.Exec(ctx, runner.Command{
		Stdin:   stdin,
		Script:  strings.Join(argv, " "), // for messages only; Args is what runs
		Args:    argv,
		Dir:     dir,
		Env:     append(append([]string(nil), s.env...), extraEnv...),
		Timeout: maxCommand,
		Output:  s.out,
	})
}

// output runs a program and returns what it printed on stdout.
func (s shell) output(ctx context.Context, argv ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = s.env
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s: %w: %s", strings.Join(argv, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func (s shell) run(ctx context.Context, script, dir string, extraEnv ...string) error {
	if script == "" {
		return nil
	}
	return runner.Exec(ctx, runner.Command{
		Script:  script,
		Dir:     dir,
		Env:     append(append([]string(nil), s.env...), extraEnv...),
		Timeout: maxCommand,
		Output:  s.out,
	})
}
