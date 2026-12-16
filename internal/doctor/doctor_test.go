package doctor

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrivateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "k")
	if c := PrivateFile("key", path, "create it"); c.Status != Fail || c.Fix != "create it" {
		t.Errorf("missing: %+v", c)
	}
	_ = os.WriteFile(path, []byte("x"), 0o600)
	if c := PrivateFile("key", path, ""); c.Status != OK {
		t.Errorf("private: %+v", c)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(path, 0o644)
		if c := PrivateFile("key", path, ""); c.Status != Fail {
			t.Errorf("world-readable: %+v", c)
		}
	}
}

func TestFailed(t *testing.T) {
	if Failed([]Check{Okf("a", ""), Warnf("b", "", "")}) || !Failed([]Check{Failf("c", "", "")}) {
		t.Error("Failed is wrong")
	}
}

func TestGitAndDisk(t *testing.T) {
	if c := Disk(t.TempDir()); c.Status == Fail {
		t.Errorf("disk: %+v", c)
	}
	if c := Git(context.Background()); c.Name != "git" {
		t.Errorf("git: %+v", c)
	}
	if got := bytesText(3 << 30); got != "3.0 GiB" {
		t.Errorf("bytesText = %q", got)
	}
}
