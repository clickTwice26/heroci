package actions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// fetchTimeout bounds fetching one action.
const fetchTimeout = 2 * time.Minute

var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Cache keeps fetched actions on this machine, one folder per commit:
// <Dir>/<owner>/<repo>/<sha>. A folder is complete or absent: it is
// fetched into a temporary folder and renamed into place.
type Cache struct {
	Dir     string
	BaseURL string // where repositories are fetched from; default https://github.com
}

// Fetch returns the folder of ref's repository at the commit its version
// names now, and that commit. A version that is a full SHA is fetched
// once; a tag or branch is resolved again each time, as on GitHub.
func (c *Cache) Fetch(ctx context.Context, ref Ref) (dir, sha string, err error) {
	if ref.Owner == "" {
		return "", "", fmt.Errorf("%s is not a repository action", ref)
	}
	repoDir := filepath.Join(c.Dir, ref.Owner, ref.Repo)
	if fullSHA.MatchString(ref.Version) {
		if done := filepath.Join(repoDir, ref.Version); exists(done) {
			return done, ref.Version, nil
		}
	}
	if err := os.MkdirAll(repoDir, 0o750); err != nil {
		return "", "", err
	}
	tmp, err := os.MkdirTemp(repoDir, ".fetch-")
	if err != nil {
		return "", "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }() // a no-op once renamed

	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	url := strings.TrimSuffix(c.baseURL(), "/") + "/" + ref.Owner + "/" + ref.Repo
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"fetch", "--quiet", "--depth", "1", "--no-tags", url, ref.Version},
	} {
		if _, err := git(ctx, tmp, args...); err != nil {
			return "", "", fmt.Errorf("fetch %s: %w", ref, err)
		}
	}
	sha, err = git(ctx, tmp, "rev-parse", "FETCH_HEAD^{commit}")
	if err != nil {
		return "", "", fmt.Errorf("fetch %s: %w", ref, err)
	}
	dir = filepath.Join(repoDir, sha)
	if exists(dir) {
		return dir, sha, nil
	}
	if _, err := git(ctx, tmp, "checkout", "--quiet", "--detach", sha); err != nil {
		return "", "", fmt.Errorf("fetch %s: %w", ref, err)
	}
	if err := os.Rename(tmp, dir); err != nil && !exists(dir) { // another job may have won
		return "", "", err
	}
	return dir, sha, nil
}

func (c *Cache) baseURL() string {
	if c.BaseURL == "" {
		return "https://github.com"
	}
	return c.BaseURL
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// Never ask for a password: a private action fails instead of hanging.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			msg = "timed out"
		}
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}
