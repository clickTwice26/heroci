package workspace

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Info describes the commit a pipeline runs for.
type Info struct {
	SHA      string `json:"sha"`           // full commit hash, empty outside a git repository
	ShortSHA string `json:"short_sha"`     // first 7 characters
	Branch   string `json:"branch"`        // empty when HEAD is detached
	Tag      string `json:"tag,omitempty"` // runs started by a tag push only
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
	out, err := runGit(ctx, gitTimeout, dir, args...)
	if err != nil {
		return ""
	}
	return out
}

// runGit runs git in dir with a timeout. Errors include git's own message.
// Git never prompts for credentials: on a server nobody could answer.
func runGit(ctx context.Context, timeout time.Duration, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// OriginRepo returns "owner/name" from the URL of the checkout's origin
// remote, for example git@github.com:acme/app.git → "acme/app", or "" if
// there is no such remote.
func OriginRepo(ctx context.Context, dir string) string {
	url := strings.TrimSuffix(git(ctx, dir, "remote", "get-url", "origin"), ".git")
	if url == "" {
		return ""
	}
	// Both "host:owner/name" (scp-like) and "scheme://host/owner/name".
	url = strings.ReplaceAll(url, ":", "/")
	parts := strings.Split(strings.TrimRight(url, "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	repo := parts[len(parts)-2] + "/" + parts[len(parts)-1]
	if !ValidRepo(repo) {
		return ""
	}
	return repo
}
