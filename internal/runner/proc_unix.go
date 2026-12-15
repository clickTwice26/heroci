//go:build unix

package runner

import (
	"os/exec"
	"syscall"
)

// useProcessGroup starts cmd in a new process group, and makes cancelling
// it send SIGTERM to the whole group rather than only the shell, so the
// commands the shell started get a chance to stop cleanly too.
func useProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
}

// killProcessGroup kills every process left in cmd's group. The group may
// already be empty; that is not an error worth reporting.
func killProcessGroup(cmd *exec.Cmd) {
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
