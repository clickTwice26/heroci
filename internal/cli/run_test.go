//go:build unix

package cli

import (
	"strings"
	"testing"
)

func TestRunSuccess(t *testing.T) {
	dir := writePipeline(t, goodPipeline)
	code, out, errOut := runCLI(t, dir, "run")
	if code != ExitOK {
		t.Fatalf("exit code %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	for _, want := range []string{"test | testing", "build | building", "Summary", "✓"} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not contain %q:\n%s", want, out)
		}
	}
}

func TestRunFailure(t *testing.T) {
	dir := writePipeline(t, "version: 1\njobs:\n  a:\n    steps: [{run: 'exit 4'}]\n")
	code, out, errOut := runCLI(t, dir, "run")
	if code != ExitFailure || !strings.Contains(errOut, "HERO-E2004") {
		t.Errorf("exit %d, stderr: %s", code, errOut)
	}
	if !strings.Contains(out, "exited with status 4") {
		t.Errorf("output does not explain the failure:\n%s", out)
	}
}

func TestRunJSONKeepsStdoutClean(t *testing.T) {
	dir := writePipeline(t, goodPipeline)
	code, out, errOut := runCLI(t, dir, "run", "--json", "test")
	if code != ExitOK {
		t.Fatalf("exit code %d: %s", code, errOut)
	}
	if !strings.HasPrefix(out, "{") || !strings.Contains(out, `"status": "success"`) {
		t.Errorf("stdout is not just the JSON result:\n%s", out)
	}
	if !strings.Contains(errOut, "test | testing") {
		t.Errorf("logs should go to stderr:\n%s", errOut)
	}
}
