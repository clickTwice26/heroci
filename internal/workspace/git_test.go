package workspace

import (
	"context"
	"os/exec"
	"testing"
)

func TestDetectOutsideGit(t *testing.T) {
	if info := Detect(context.Background(), t.TempDir()); info != (Info{}) {
		t.Errorf("got %+v, want empty", info)
	}
}

func TestDetectInRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "trunk"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "first"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	info := Detect(context.Background(), dir)
	if len(info.SHA) != 40 || info.ShortSHA != info.SHA[:7] || info.Branch != "trunk" {
		t.Errorf("got %+v", info)
	}
}
