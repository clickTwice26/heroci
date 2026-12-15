package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodPipeline = `version: 1
jobs:
  test:
    steps:
      - run: echo testing
  build:
    needs: [test]
    steps:
      - run: echo building
`

func writePipeline(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hero.yml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name     string
		content  string // empty: no hero.yml at all
		args     []string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{"valid", goodPipeline, nil, ExitOK, "is valid: 2 job(s)", ""},
		{"missing file", "", nil, ExitInvalidConfig, "", "HERO-E1001"},
		{"invalid", "version: 1\njobs:\n  a:\n    needs: [x]\n    steps: [{run: y}]\n", nil, ExitInvalidConfig, "", `line 4: jobs.a.needs: unknown job "x"`},
		{"valid JSON", goodPipeline, []string{"--json"}, ExitOK, `"valid": true`, ""},
		{"invalid JSON lists problems", "version: 2\njobs:\n  a:\n    steps: [{run: y}]\n", []string{"--json"}, ExitInvalidConfig, `"line": 1`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.content != "" {
				dir = writePipeline(t, tt.content)
			}
			code, out, errOut := runCLI(t, dir, append([]string{"validate"}, tt.args...)...)
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d\nstderr: %s", code, tt.wantCode, errOut)
			}
			if !strings.Contains(out, tt.wantOut) {
				t.Errorf("stdout %q does not contain %q", out, tt.wantOut)
			}
			if !strings.Contains(errOut, tt.wantErr) {
				t.Errorf("stderr %q does not contain %q", errOut, tt.wantErr)
			}
		})
	}
}
