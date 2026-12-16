// Package doctor holds the result of health checks, and the checks that
// do not depend on heroci's own packages. `hero doctor` prints them; the
// server adds its own (see server.Doctor).
package doctor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Status is the result of one check.
type Status string

// Statuses, from good to bad.
const (
	OK   Status = "ok"
	Warn Status = "warn" // works, but needs attention
	Fail Status = "fail" // broken: heroci will not work properly
)

// Check is one finding.
type Check struct {
	Name   string `json:"name"`
	Status Status `json:"status"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"` // what to do, when not ok
}

// Okf is a check that passed.
func Okf(name, format string, args ...any) Check {
	return Check{Name: name, Status: OK, Detail: fmt.Sprintf(format, args...)}
}

// Warnf is a check that needs attention.
func Warnf(name, fix, format string, args ...any) Check {
	return Check{Name: name, Status: Warn, Detail: fmt.Sprintf(format, args...), Fix: fix}
}

// Failf is a check that failed.
func Failf(name, fix, format string, args ...any) Check {
	return Check{Name: name, Status: Fail, Detail: fmt.Sprintf(format, args...), Fix: fix}
}

// Failed reports whether any check failed.
func Failed(checks []Check) bool {
	for _, c := range checks {
		if c.Status == Fail {
			return true
		}
	}
	return false
}

// Git checks that git is installed: heroci clones and checks out with it.
func Git(ctx context.Context) Check {
	path, err := exec.LookPath("git")
	if err != nil {
		return Failf("git", "install git (apt install git, dnf install git, ...)", "git is not installed")
	}
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return Failf("git", "check the git installation", "git --version failed: %v", err)
	}
	return Okf("git", "%s", strings.TrimSpace(string(out)))
}

// PrivateFile checks that a file exists and only its owner can read it.
func PrivateFile(name, path, fixMissing string) Check {
	info, err := os.Stat(path)
	if err != nil {
		return Failf(name, fixMissing, "%v", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return Failf(name, "chmod 600 "+path, "%s is readable by others (mode %v)", path, info.Mode().Perm())
	}
	return Okf(name, "%s (mode %v)", path, info.Mode().Perm())
}
