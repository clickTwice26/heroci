package glob

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestMatch(t *testing.T) {
	cases := []struct {
		pattern, name string
		want          bool
	}{
		{"go.sum", "go.sum", true},
		{"*.go", "main.go", true},
		{"*.go", "cmd/main.go", false},
		{"**/*.go", "main.go", true},
		{"**/*.go", "a/b/c.go", true},
		{"src/**", "src/a/b", true},
		{"src/**", "src", true},
		{"src/**/x.txt", "src/x.txt", true},
		{"src/**/x.txt", "other/x.txt", false},
		{"[ab].txt", "a.txt", true},
		{"dist/app", "dist/app", true},
		{"./dist/app", "dist/app", true},
	}
	for _, c := range cases {
		if got := Match(c.pattern, c.name); got != c.want {
			t.Errorf("Match(%q, %q) = %v, want %v", c.pattern, c.name, got, c.want)
		}
	}
}

func TestValid(t *testing.T) {
	for _, bad := range []string{"", "/etc/passwd", "../x", "a/../../b", "[a"} {
		if Valid(bad) == nil {
			t.Errorf("Valid(%q) = nil, want an error", bad)
		}
	}
	for _, good := range []string{"go.sum", "**/*.go", "dist/"} {
		if err := Valid(good); err != nil {
			t.Errorf("Valid(%q) = %v", good, err)
		}
	}
}

func TestFiles(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"go.sum", "a/b.go", "a/c.txt", ".git/x.go", "z.go"} {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Files(root, []string{"**/*.go", "go.sum"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a/b.go", "go.sum", "z.go"}
	if !slices.Equal(got, want) {
		t.Errorf("Files = %v, want %v", got, want)
	}
}
