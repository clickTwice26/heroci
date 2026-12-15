package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// sourceRepo is a git repository standing in for GitHub.
type sourceRepo struct {
	t   *testing.T
	dir string
}

func newSourceRepo(t *testing.T) *sourceRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	r := &sourceRepo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	return r
}

func (r *sourceRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// commit writes a file and commits it, returning the new commit's SHA.
func (r *sourceRepo) commit(file, content string) string {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, file), []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
	r.git("add", file)
	r.git("commit", "-q", "-m", "change "+file)
	return Detect(context.Background(), r.dir).SHA
}

func TestMirrorSyncCheckoutRemove(t *testing.T) {
	ctx := context.Background()
	src := newSourceRepo(t)
	first := src.commit("a.txt", "one")

	m := NewMirrors(t.TempDir())
	if err := m.Sync(ctx, "acme/app", src.dir); err != nil {
		t.Fatalf("first sync (clone): %v", err)
	}
	second := src.commit("a.txt", "two")
	if err := m.Sync(ctx, "acme/app", src.dir); err != nil {
		t.Fatalf("second sync (fetch): %v", err)
	}

	for sha, want := range map[string]string{first: "one", second: "two"} {
		dir := filepath.Join(t.TempDir(), "work")
		if err := m.Checkout(ctx, "acme/app", sha, dir); err != nil {
			t.Fatalf("checkout %s: %v", sha, err)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(got) != want {
			t.Errorf("checkout of %s has %q, want %q", sha[:7], got, want)
		}
		if err := m.Remove(ctx, "acme/app", dir); err != nil {
			t.Fatalf("remove: %v", err)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("worktree %s still exists", dir)
		}
	}
}

func TestMirrorErrors(t *testing.T) {
	ctx := context.Background()
	m := NewMirrors(t.TempDir())

	for _, repo := range []string{"../x", "a/../b", "noslash", "a/b/c"} {
		if err := m.Sync(ctx, repo, "/nowhere"); err == nil {
			t.Errorf("Sync(%q) should refuse the name", repo)
		}
	}

	err := m.Sync(ctx, "acme/missing", filepath.Join(t.TempDir(), "does-not-exist"))
	if code, _ := errcode.Of(err); code != errcode.GitFetch {
		t.Errorf("code = %q, want %s (err: %v)", code, errcode.GitFetch, err)
	}
	if _, statErr := os.Stat(filepath.Join(m.root, "acme/missing.git")); !os.IsNotExist(statErr) {
		t.Error("a failed clone must not leave a mirror behind")
	}
}
