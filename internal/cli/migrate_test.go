package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
)

const ghWorkflow = `on:
  push: { branches: [main] }
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: go test ./...
      - uses: actions/download-artifact@v4
`

func ghRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	wf := filepath.Join(dir, ".github", "workflows")
	if err := os.MkdirAll(wf, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wf, "ci.yml"), []byte(ghWorkflow), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestMigrateWritesHeroYML(t *testing.T) {
	dir := ghRepo(t)
	code, out, errOut := runCLI(t, dir, "migrate", "github-actions")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if _, err := config.Load(filepath.Join(dir, "hero.yml")); err != nil {
		t.Errorf("hero.yml: %v", err)
	}
	for _, want := range []string{"Needs your attention (1)", "actions/download-artifact@v4", "wrote hero.yml from 1 workflow(s)"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	code, _, errOut = runCLI(t, dir, "migrate", "github-actions")
	if code != ExitInvalidConfig || !strings.Contains(errOut, "error: hero.yml already exists") {
		t.Errorf("second run: exit %d: %s", code, errOut)
	}
	if code, _, errOut = runCLI(t, dir, "migrate", "github-actions", "--force"); code != ExitOK {
		t.Errorf("--force: exit %d: %s", code, errOut)
	}
}

func TestMigrateToStdout(t *testing.T) {
	dir := ghRepo(t)
	code, out, errOut := runCLI(t, dir, "migrate", "github-actions", "--out", "-")
	if code != ExitOK || !strings.HasPrefix(out, "version: 1\n") || !strings.Contains(errOut, "converted 1 workflow(s)") {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "hero.yml")); err == nil {
		t.Error("--out - wrote hero.yml")
	}
}

func TestMigrateJSON(t *testing.T) {
	code, out, _ := runCLI(t, ghRepo(t), "migrate", "github-actions", "--out", "-", "--json")
	var got migrateOutput
	if code != ExitOK || json.Unmarshal([]byte(out), &got) != nil || !strings.Contains(got.YAML, "jobs:") || got.Report.Count("manual") != 1 {
		t.Errorf("exit %d: %s", code, out)
	}
}

func TestMigrateErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"no source":      {"migrate"},
		"unknown source": {"migrate", "gitlab"},
	} {
		if code, _, errOut := runCLI(t, t.TempDir(), args...); code != ExitUsage {
			t.Errorf("%s: exit %d: %s", name, code, errOut)
		}
	}
	code, _, errOut := runCLI(t, t.TempDir(), "migrate", "github-actions")
	if code != ExitInvalidConfig || !strings.Contains(errOut, "HERO-E1401") {
		t.Errorf("no workflows: exit %d: %s", code, errOut)
	}
}
