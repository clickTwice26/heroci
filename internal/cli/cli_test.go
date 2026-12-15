package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// runCLI runs hero with args in dir and returns the exit code and output.
func runCLI(t *testing.T, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	app := &App{Version: "test", Dir: dir, Stdout: &out, Stderr: &errOut}
	code = app.Run(context.Background(), args)
	return code, out.String(), errOut.String()
}

func TestRun(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{"no arguments shows usage", nil, ExitUsage, "", "Usage: hero"},
		{"unknown command", []string{"nope"}, ExitUsage, "", `unknown command "nope"`},
		{"version", []string{"version"}, ExitOK, "hero test", ""},
		{"--version", []string{"--version"}, ExitOK, "hero test", ""},
		{"explain lists codes", []string{"explain"}, ExitOK, "HERO-E1003", ""},
		{"explain one code", []string{"explain", "HERO-E1102"}, ExitOK, "cycle", ""},
		{"explain unknown code", []string{"explain", "HERO-E9999"}, ExitUsage, "", "HERO-E0001"},
		{"explain as JSON", []string{"explain", "--json", "HERO-E1001"}, ExitOK, `"Code": "HERO-E1001"`, ""},
		{"bad flag", []string{"version", "--nope"}, ExitUsage, "", "bad flags"},
		{"help for a command", []string{"help", "explain"}, ExitOK, "-json", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := runCLI(t, t.TempDir(), tt.args...)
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
