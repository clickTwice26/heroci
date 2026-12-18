package artifacts

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/archive"
)

func TestSaveListOpenPrune(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "dist"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "dist", "app"), []byte("bin"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := RunDir(root, 7)

	info, err := Save(dir, ws, "build[os=linux]", []string{"dist", "report.xml"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size == 0 || len(info.Missing) != 1 {
		t.Errorf("info = %+v", info)
	}
	if _, err := Save(dir, ws, "none", []string{"nope"}, time.Hour); err == nil {
		t.Error("saving nothing worked")
	}

	list, err := List(dir)
	if err != nil || len(list) != 1 || list[0].Job != "build[os=linux]" {
		t.Fatalf("List = %+v, %v", list, err)
	}

	rc, _, err := Open(dir, "build[os=linux]")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := archive.Unpack(rc, out); err != nil {
		t.Fatal(err)
	}
	_ = rc.Close()
	if data, _ := os.ReadFile(filepath.Join(out, "dist", "app")); string(data) != "bin" {
		t.Errorf("unpacked %q", data)
	}

	if n, _ := Prune(root, time.Now()); n != 0 {
		t.Errorf("pruned %d before expiry", n)
	}
	if n, _ := Prune(root, time.Now().Add(2*time.Hour)); n != 1 {
		t.Errorf("pruned %d after expiry, want 1", n)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("empty run folder kept")
	}
}
