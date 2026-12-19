package workspace

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// Has reports whether a mirror of repo exists (Sync made one before).
func (m *Mirrors) Has(repo string) bool {
	dir, err := m.gitDir(repo)
	if err != nil {
		return false
	}
	_, err = os.Stat(dir)
	return err == nil
}

// DefaultBranch returns the branch the mirror's HEAD points to: the
// repository's default branch when it was cloned.
func (m *Mirrors) DefaultBranch(ctx context.Context, repo string) (string, error) {
	gitDir, err := m.gitDir(repo)
	if err != nil {
		return "", err
	}
	defer m.lock(repo)()
	ref, err := runGit(ctx, gitTimeout, gitDir, "symbolic-ref", "--quiet", "HEAD")
	branch, ok := strings.CutPrefix(ref, "refs/heads/")
	if err != nil || !ok {
		return "", fmt.Errorf("cannot tell the default branch of %s", repo)
	}
	return branch, nil
}

// fullSHA is a commit ID as git prints it; anything else could be read
// by git as an option or a revision expression.
var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// ReadFile returns the content of name (a path in the repository) at
// commit sha, without checking anything out.
func (m *Mirrors) ReadFile(ctx context.Context, repo, sha, name string) ([]byte, error) {
	gitDir, err := m.gitDir(repo)
	if err != nil {
		return nil, err
	}
	if !fullSHA.MatchString(sha) || strings.HasPrefix(name, "-") || strings.Contains(name, ":") {
		return nil, fmt.Errorf("cannot read %q at %q", name, sha)
	}
	defer m.lock(repo)()
	out, err := runGit(ctx, gitTimeout, gitDir, "show", sha+":"+name)
	if err != nil {
		return nil, fmt.Errorf("read %s at %s of %s: %w", name, shortSHA(sha), repo, err)
	}
	return []byte(out), nil
}

// ChangedFiles lists the files that differ between from and sha (a full
// commit SHA), for on.push.paths and on.pull_request.paths. from is a full
// SHA (a push's previous commit) or a branch name (a pull request's base).
// Only changes made since the two last shared a commit count, as in a pull
// request's "Files changed" tab: what was merged into the base meanwhile
// does not. A rename lists both names.
func (m *Mirrors) ChangedFiles(ctx context.Context, repo, from, sha string) ([]string, error) {
	gitDir, err := m.gitDir(repo)
	if err != nil {
		return nil, err
	}
	if !fullSHA.MatchString(sha) {
		return nil, fmt.Errorf("invalid commit %q", sha)
	}
	if !fullSHA.MatchString(from) {
		if !validBranch(ctx, from) {
			return nil, fmt.Errorf("invalid branch name %q", from)
		}
		from = "refs/heads/" + from
	}
	defer m.lock(repo)()

	base, err := runGit(ctx, gitTimeout, gitDir, "merge-base", from, sha)
	if err != nil {
		return nil, fmt.Errorf("compare %s with %s in %s: %w", from, shortSHA(sha), repo, err)
	}
	out, err := runGit(ctx, gitTimeout*6, gitDir, "diff", "--name-only", "--no-renames", "-z", base, sha)
	if err != nil {
		return nil, fmt.Errorf("list changed files of %s in %s: %w", shortSHA(sha), repo, err)
	}
	var files []string
	for name := range strings.SplitSeq(out, "\x00") {
		if name != "" {
			files = append(files, name)
		}
	}
	return files, nil
}
