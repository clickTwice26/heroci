package runner

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// DefaultGrace is how long a stopped command gets to exit after SIGTERM
// before it and its whole process group are killed.
const DefaultGrace = 10 * time.Second

// Command is one shell script to run.
type Command struct {
	Script  string
	Dir     string
	Env     []string // the complete environment, as KEY=VALUE
	Timeout time.Duration
	Grace   time.Duration // 0 means DefaultGrace
	Output  io.Writer     // receives stdout and stderr
	// Args, when set, is run instead of the shell, with Script left to
	// it: a step in a container is `docker exec ... sh -e -c <script>`.
	Args []string
	// Stdin is the command's input; nil: none.
	Stdin io.Reader
}

// Exec runs c and waits for it. It returns nil when the script exits with
// status 0, an errcode.StepFailed error for other statuses, an
// errcode.StepTimeout error when the timeout is reached, and the context's
// error when ctx is cancelled.
func Exec(ctx context.Context, c Command) error {
	runCtx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()

	shell, args := shellCommand(c.Script)
	if len(c.Args) > 0 {
		shell, args = c.Args[0], c.Args[1:]
	}
	cmd := exec.CommandContext(runCtx, shell, args...)
	cmd.Dir = c.Dir
	cmd.Env = c.Env
	cmd.Stdin = c.Stdin
	cmd.Stdout = c.Output
	cmd.Stderr = c.Output
	cmd.WaitDelay = c.Grace
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = DefaultGrace
	}
	useProcessGroup(cmd)

	err := cmd.Run()
	if cmd.Process != nil {
		// Background processes the script started may still be alive.
		killProcessGroup(cmd)
	}

	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		return errcode.New(errcode.StepTimeout, "timed out after %s", c.Timeout)
	case err == nil, errors.Is(err, exec.ErrWaitDelay):
		// ErrWaitDelay: the script exited 0 but a background process kept
		// its output open. That process has been killed above.
		return nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return errcode.New(errcode.StepFailed, "exited with status %d", exitErr.ExitCode())
	}
	return errcode.Wrap(errcode.StepFailed, err, "could not start the shell")
}

// shellCommand returns the shell and arguments for a script. Bash is used
// when available with -e (stop on the first failing command) and
// -o pipefail (a failing command inside a pipe fails the step), so a step
// fails when any of its commands fails. Plain sh is the fallback.
func shellCommand(script string) (string, []string) {
	if bash, err := exec.LookPath("bash"); err == nil {
		return bash, []string{"--noprofile", "--norc", "-e", "-o", "pipefail", "-c", script}
	}
	return "sh", []string{"-e", "-c", script}
}
