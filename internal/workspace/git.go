package workspace

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"time"
)

// Info describes the commit a pipeline runs for.
type Info struct {
	SHA      string `json:"sha"`       // full commit hash, empty outside a git repository
	ShortSHA string `json:"short_sha"` // first 7 characters
	Branch   string `json:"branch"`    // empty when HEAD is detached
}

// gitTimeout bounds every git call; reading local refs is fast.
const gitTimeout = 5 * time.Second

// Detect reads Info from the git checkout at dir. Outside a git repository
// it returns an empty Info and no error: running a pipeline does not require git.
func Detect(ctx context.Context, dir string) Info {
	sha := git(ctx, dir, "rev-parse", "HEAD")
	if sha == "" {
		return Info{}
	}
	info := Info{SHA: sha, ShortSHA: sha[:min(7, len(sha))]}
	info.Branch = git(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	return info
}

// git runs a git command and returns its trimmed output, or "" on any error.
func git(ctx context.Context, dir string, args ...string) string {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return ""
	}
	return strings.TrimSpace(out.String())
}
