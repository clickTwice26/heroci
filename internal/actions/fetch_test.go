package actions

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeGitHub makes <base>/acme/hello, a repository with an action, and
// returns base as a URL and the commit tagged v1.
func fakeGitHub(t *testing.T, files map[string]string) (base, sha string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "acme", "hello")
	run := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	for name, content := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q", "-b", "main")
	run("add", ".")
	run("commit", "-q", "-m", "action")
	run("tag", "-a", "v1", "-m", "v1")
	run("config", "uploadpack.allowAnySHA1InWant", "true")
	return "file://" + root, run("rev-parse", "HEAD")
}

func TestFetch(t *testing.T) {
	base, sha := fakeGitHub(t, map[string]string{"action.yml": "name: hello\nruns: {using: composite, steps: []}\n"})
	c := &Cache{Dir: t.TempDir(), BaseURL: base}
	ctx := context.Background()

	dir, got, err := c.Fetch(ctx, Ref{Owner: "acme", Repo: "hello", Version: "v1"})
	if err != nil || got != sha || dir != filepath.Join(c.Dir, "acme", "hello", sha) {
		t.Fatalf("Fetch v1 = %s, %s, %v", dir, got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "action.yml")); err != nil {
		t.Errorf("action.yml: %v", err)
	}
	// By SHA, and again by tag: the same folder.
	for _, version := range []string{sha, "v1", "main"} {
		if d, _, err := c.Fetch(ctx, Ref{Owner: "acme", Repo: "hello", Version: version}); err != nil || d != dir {
			t.Errorf("Fetch %s = %s, %v", version, d, err)
		}
	}
	if _, _, err := c.Fetch(ctx, Ref{Owner: "acme", Repo: "hello", Version: "v9"}); err == nil {
		t.Error("an unknown version was fetched")
	}
	if _, _, err := c.Fetch(ctx, Ref{Owner: "acme", Repo: "missing", Version: "v1"}); err == nil {
		t.Error("an unknown repository was fetched")
	}
	entries, _ := os.ReadDir(filepath.Join(c.Dir, "acme", "hello"))
	if len(entries) != 1 {
		t.Errorf("left behind: %v", entries)
	}
}
