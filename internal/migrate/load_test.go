package migrate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
)

func TestLoadDir(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"b.yaml":    "on: push\njobs:\n  b:\n    steps: [{run: make}]\n",
		"a.yml":     "on: push\njobs:\n  a:\n    steps: [{run: make}]\n",
		"notes.txt": "not a workflow",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	all, err := LoadDir(dir, nil)
	if err != nil || len(all) != 2 || all[0].File != "a.yml" || all[1].File != "b.yaml" {
		t.Fatalf("LoadDir = %v, %v", all, err)
	}
	one, err := LoadDir(dir, []string{"b.yaml"})
	if err != nil || len(one) != 1 || one[0].File != "b.yaml" {
		t.Errorf("only b.yaml = %v, %v", one, err)
	}
	for name, only := range map[string][]string{"missing file": {"c.yml"}, "not a .yml file": {"notes.txt"}} {
		if _, err := LoadDir(dir, only); !isCode(err, errcode.MigrateInput) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := LoadDir(filepath.Join(dir, "none"), nil); !isCode(err, errcode.MigrateInput) {
		t.Errorf("missing dir: err = %v", err)
	}
}

func isCode(err error, want errcode.Code) bool {
	code, ok := errcode.Of(err)
	return ok && code == want
}
