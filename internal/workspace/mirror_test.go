package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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

func TestMirrorResolve(t *testing.T) {
	ctx := context.Background()
	src := newSourceRepo(t)
	sha := src.commit("a.txt", "one")
	src.git("branch", "release/1.0")

	m := NewMirrors(t.TempDir())
	if err := m.Sync(ctx, "acme/app", src.dir); err != nil {
		t.Fatal(err)
	}
	for _, branch := range []string{"main", "release/1.0"} {
		if got, err := m.Resolve(ctx, "acme/app", branch); err != nil || got != sha {
			t.Errorf("Resolve(%q) = %q, %v; want %s", branch, got, err, sha)
		}
	}
	for _, branch := range []string{"nope", "", "-x", "--upload-pack=evil", "a..b", "HEAD~1"} {
		if got, err := m.Resolve(ctx, "acme/app", branch); err == nil {
			t.Errorf("Resolve(%q) = %q, want an error", branch, got)
		}
	}
}

func TestOriginRepo(t *testing.T) {
	ctx := context.Background()
	src := newSourceRepo(t)
	if got := OriginRepo(ctx, src.dir); got != "" {
		t.Errorf("without origin: %q", got)
	}
	src.git("remote", "add", "origin", "placeholder")
	for url, want := range map[string]string{
		"git@github.com:acme/app.git":          "acme/app",
		"https://github.com/acme/app.git":      "acme/app",
		"https://github.com/acme/app":          "acme/app",
		"ssh://git@github.com:22/acme/web.git": "acme/web",
		"/local/path/only":                     "path/only",
	} {
		src.git("remote", "remove", "origin")
		src.git("remote", "add", "origin", url)
		if got := OriginRepo(ctx, src.dir); got != want {
			t.Errorf("OriginRepo(%s) = %q, want %q", url, got, want)
		}
	}
}

func TestRemoteHeads(t *testing.T) {
	src := newSourceRepo(t)
	main := src.commit("a", "1")
	src.git("checkout", "-q", "-b", "dev")
	dev := src.commit("b", "2")
	src.git("tag", "v1")

	heads, err := RemoteHeads(context.Background(), src.dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(heads) != 2 || heads["main"] != main || heads["dev"] != dev {
		t.Errorf("heads = %v", heads)
	}
	if _, err := RemoteHeads(context.Background(), filepath.Join(t.TempDir(), "none")); err == nil {
		t.Error("missing repository listed")
	}
}

func TestMirrorDefaultBranchAndReadFile(t *testing.T) {
	ctx := context.Background()
	src := newSourceRepo(t)
	sha := src.commit("hero.yml", "version: 1\n")

	m := NewMirrors(t.TempDir())
	if m.Has("acme/app") {
		t.Fatal("Has before Sync")
	}
	if err := m.Sync(ctx, "acme/app", src.dir); err != nil {
		t.Fatal(err)
	}
	if !m.Has("acme/app") {
		t.Error("Has after Sync = false")
	}
	if b, err := m.DefaultBranch(ctx, "acme/app"); err != nil || b != "main" {
		t.Errorf("DefaultBranch = %q, %v", b, err)
	}
	if data, err := m.ReadFile(ctx, "acme/app", sha, "hero.yml"); err != nil || string(data) != "version: 1" {
		t.Errorf("ReadFile = %q, %v", data, err)
	}
	for _, bad := range []string{"main", "HEAD", "--output=x"} {
		if _, err := m.ReadFile(ctx, "acme/app", bad, "hero.yml"); err == nil {
			t.Errorf("ReadFile at %q worked; only full SHAs are allowed", bad)
		}
	}
	if _, err := m.ReadFile(ctx, "acme/app", sha, "missing.yml"); err == nil {
		t.Error("ReadFile of a missing file worked")
	}
}

func TestMirrorChangedFiles(t *testing.T) {
	ctx := context.Background()
	src := newSourceRepo(t)
	first := src.commit("a.txt", "1")
	src.git("checkout", "-q", "-b", "feature")
	src.commit("b.txt", "1")
	head := src.commit("c.txt", "1")
	src.git("checkout", "-q", "main")
	src.commit("a.txt", "2") // merged into the base meanwhile: not the pull request's change

	m := NewMirrors(t.TempDir())
	if err := m.Sync(ctx, "acme/app", src.dir); err != nil {
		t.Fatal(err)
	}
	if got, err := m.ChangedFiles(ctx, "acme/app", first, head); err != nil || !slices.Equal(got, []string{"b.txt", "c.txt"}) {
		t.Errorf("since a commit = %v, %v", got, err)
	}
	if got, err := m.ChangedFiles(ctx, "acme/app", "main", head); err != nil || !slices.Equal(got, []string{"b.txt", "c.txt"}) {
		t.Errorf("since a branch = %v, %v", got, err)
	}
	for _, bad := range [][2]string{{"--output=x", head}, {"main", "main"}, {strings.Repeat("0", 40), head}} {
		if _, err := m.ChangedFiles(ctx, "acme/app", bad[0], bad[1]); err == nil {
			t.Errorf("ChangedFiles(%q, %q) worked", bad[0], bad[1])
		}
	}
}
