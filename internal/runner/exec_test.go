//go:build unix

package runner

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
)

func execScript(t *testing.T, ctx context.Context, script string, timeout time.Duration) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := Exec(ctx, Command{
		Script:  script,
		Dir:     t.TempDir(),
		Env:     []string{"PATH=" + os.Getenv("PATH"), "GREETING=hello"},
		Timeout: timeout,
		Grace:   200 * time.Millisecond,
		Output:  &out,
	})
	return out.String(), err
}

func TestExec(t *testing.T) {
	tests := []struct {
		name     string
		script   string
		wantCode errcode.Code // empty means success
		wantOut  string
	}{
		{"success with env", `echo "$GREETING"`, "", "hello"},
		{"stderr is captured", `echo oops >&2`, "", "oops"},
		{"exit status", `exit 3`, errcode.StepFailed, ""},
		{"first failing command stops the script", "false\necho unreachable", errcode.StepFailed, ""},
		{"failure inside a pipe", `false | cat`, errcode.StepFailed, ""},
		{"runs in Dir", `test -w "$(pwd)" && echo inside`, "", "inside"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := execScript(t, context.Background(), tt.script, 10*time.Second)
			if code, _ := errcode.Of(err); code != tt.wantCode {
				t.Fatalf("code = %q, want %q (err: %v)", code, tt.wantCode, err)
			}
			if !strings.Contains(out, tt.wantOut) || strings.Contains(out, "unreachable") {
				t.Errorf("output %q, want it to contain %q", out, tt.wantOut)
			}
		})
	}
}

func TestExecTimeoutKillsTheWholeProcessGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	start := time.Now()

	// The child ignores SIGTERM, so only the final SIGKILL can stop it.
	script := `(trap '' TERM; exec sleep 60) & echo $! > ` + pidFile + `; wait`
	_, err := execScript(t, context.Background(), script, 300*time.Millisecond)

	if code, _ := errcode.Of(err); code != errcode.StepTimeout {
		t.Fatalf("code = %q, want %s (err: %v)", code, errcode.StepTimeout, err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("took %v; the timeout did not stop the step", elapsed)
	}
	assertProcessGone(t, pidFile)
}

func TestExecSuccessCleansUpBackgroundProcesses(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	script := `sleep 60 & echo $! > ` + pidFile
	if _, err := execScript(t, context.Background(), script, 10*time.Second); err != nil {
		t.Fatalf("Exec: %v", err)
	}
	assertProcessGone(t, pidFile)
}

func TestExecCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)

	_, err := execScript(t, ctx, "sleep 60", 10*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// assertProcessGone fails if the process whose PID is in pidFile still runs.
func assertProcessGone(t *testing.T, pidFile string) {
	t.Helper()
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) != nil {
			return // no such process
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("process %d is still running", pid)
}
