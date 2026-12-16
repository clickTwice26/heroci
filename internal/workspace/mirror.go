package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// fetchTimeout bounds a clone or fetch; large first clones can be slow.
const fetchTimeout = 15 * time.Minute

// repoName is "owner/name" with GitHub's allowed characters. Checked
// before a name becomes part of a path, so "../" can never sneak in.
var repoName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// Mirrors keeps one bare mirror per repository under root, and checks out
// commits from them into worktrees. After the first clone, a new run only
// fetches the new commits, and a checkout copies nothing over the network.
type Mirrors struct {
	root  string
	mu    sync.Mutex
	locks map[string]*sync.Mutex // one per repository: git does not like concurrent writers
}

// NewMirrors returns mirrors stored under root.
func NewMirrors(root string) *Mirrors {
	return &Mirrors{root: root, locks: map[string]*sync.Mutex{}}
}

// lock serializes git operations on one repository.
func (m *Mirrors) lock(repo string) func() {
	m.mu.Lock()
	l, ok := m.locks[repo]
	if !ok {
		l = &sync.Mutex{}
		m.locks[repo] = l
	}
	m.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// ValidRepo reports whether name is a safe "owner/name" repository name.
func ValidRepo(name string) bool {
	return repoName.MatchString(name) && !strings.Contains(name, "..")
}

func (m *Mirrors) gitDir(repo string) (string, error) {
	if !ValidRepo(repo) {
		return "", fmt.Errorf("invalid repository name %q", repo)
	}
	return filepath.Join(m.root, repo+".git"), nil
}

// Sync makes the mirror of repo match cloneURL: cloned the first time,
// fetched after that.
func (m *Mirrors) Sync(ctx context.Context, repo, cloneURL string) error {
	dir, err := m.gitDir(repo)
	if err != nil {
		return err
	}
	defer m.lock(repo)()

	if _, err := os.Stat(dir); err == nil {
		_, err := runGit(ctx, fetchTimeout, dir, "fetch", "--prune", "--quiet", "origin")
		return wrapFetch(repo, err)
	}
	return wrapFetch(repo, m.clone(ctx, dir, cloneURL))
}

// clone clones into a temporary directory and renames it into place, so a
// clone interrupted by a crash never looks like a complete mirror.
func (m *Mirrors) clone(ctx context.Context, dir, cloneURL string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o750); err != nil {
		return err
	}
	tmp := dir + ".partial"
	if err := os.RemoveAll(tmp); err != nil { // left over from an earlier crash
		return err
	}
	if _, err := runGit(ctx, fetchTimeout, "", "clone", "--mirror", "--quiet", cloneURL, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, dir)
}

func wrapFetch(repo string, err error) error {
	if err == nil {
		return nil
	}
	return errcode.Wrap(errcode.GitFetch, err, "fetch %s", repo)
}

// Checkout creates a worktree of commit sha at dir, detached from any branch.
func (m *Mirrors) Checkout(ctx context.Context, repo, sha, dir string) error {
	gitDir, err := m.gitDir(repo)
	if err != nil {
		return err
	}
	defer m.lock(repo)()

	_, err = runGit(ctx, gitTimeout*6, gitDir, "worktree", "add", "--detach", "--force", "--quiet", dir, sha)
	if err != nil {
		return fmt.Errorf("check out %s of %s: %w", shortSHA(sha), repo, err)
	}
	return nil
}

// Remove deletes a worktree made by Checkout. It also cleans up after
// worktrees whose directory is already gone (for example after a crash).
func (m *Mirrors) Remove(ctx context.Context, repo, dir string) error {
	gitDir, err := m.gitDir(repo)
	if err != nil {
		return err
	}
	defer m.lock(repo)()

	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove worktree %s: %w", dir, err)
	}
	_, err = runGit(ctx, gitTimeout, gitDir, "worktree", "prune")
	return err
}

func shortSHA(sha string) string {
	return sha[:min(7, len(sha))]
}

// Resolve returns the commit a branch points to in the mirror of repo, as
// of its last Sync.
func (m *Mirrors) Resolve(ctx context.Context, repo, branch string) (string, error) {
	gitDir, err := m.gitDir(repo)
	if err != nil {
		return "", err
	}
	if !validBranch(ctx, branch) {
		return "", fmt.Errorf("invalid branch name %q", branch)
	}
	defer m.lock(repo)()

	sha, err := runGit(ctx, gitTimeout, gitDir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch+"^{commit}")
	if err != nil || sha == "" {
		return "", fmt.Errorf("branch %q not found in %s", branch, repo)
	}
	return sha, nil
}

// validBranch asks git whether name is a valid branch name. Names starting
// with "-" are refused first: git would read them as options.
func validBranch(ctx context.Context, name string) bool {
	if name == "" || strings.HasPrefix(name, "-") {
		return false
	}
	_, err := runGit(ctx, gitTimeout, "", "check-ref-format", "--branch", name)
	return err == nil
}

// RemoteHeads returns the branches of the repository at cloneURL and the
// commit each points to, without fetching anything.
func RemoteHeads(ctx context.Context, cloneURL string) (map[string]string, error) {
	out, err := runGit(ctx, fetchTimeout, "", "ls-remote", "--heads", cloneURL)
	if err != nil {
		return nil, errcode.Wrap(errcode.GitFetch, err, "list the branches of %s", cloneURL)
	}
	heads := map[string]string{}
	for line := range strings.Lines(out) {
		sha, ref, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if branch, isBranch := strings.CutPrefix(ref, "refs/heads/"); ok && isBranch {
			heads[branch] = sha
		}
	}
	return heads, nil
}
