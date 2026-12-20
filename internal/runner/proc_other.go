//go:build !unix

package runner

import "os/exec"

// On systems without process groups (heroci supports only Linux and macOS) only the
// shell itself is stopped: exec.CommandContext kills it on cancel.
func useProcessGroup(*exec.Cmd) {}

func killProcessGroup(*exec.Cmd) {}
