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

func TestRunUsesAndMasksLocalSecrets(t *testing.T) {
	t.Setenv("HERO_TEST_SECRET_X", "s3cr3t-value")
	dir := writePipeline(t, "version: 1\njobs:\n  a:\n    secrets: [HERO_TEST_SECRET_X]\n    steps: [{run: 'echo got $HERO_TEST_SECRET_X'}]\n")
	code, _, errOut := runCLI(t, dir, "run")
	// HERO_ names are reserved: validation stops it before anything runs.
	if code != ExitInvalidConfig || !strings.Contains(errOut, "reserved") {
		t.Fatalf("exit %d: %s", code, errOut)
	}

	t.Setenv("TEST_SECRET_X", "s3cr3t-value")
	dir = writePipeline(t, "version: 1\njobs:\n  a:\n    secrets: [TEST_SECRET_X, TEST_SECRET_UNSET]\n    steps: [{run: 'echo got $TEST_SECRET_X'}]\n")
	if code, _, _ = runCLI(t, dir, "run"); code != ExitFailure {
		t.Errorf("missing secret: exit %d", code)
	}
	dir = writePipeline(t, "version: 1\njobs:\n  a:\n    secrets: [TEST_SECRET_X]\n    steps: [{run: 'echo got $TEST_SECRET_X'}]\n")
	code, out, errOut := runCLI(t, dir, "run")
	if code != ExitOK || !strings.Contains(out, "got ***") || strings.Contains(out, "s3cr3t") {
		t.Errorf("exit %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}
}

func TestLocalSkipDir(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	a, b := localSkipDir("/src/one", false), localSkipDir("/src/two", false)
	if a == "" || a == b {
		t.Errorf("checkouts must get their own folder: %q, %q", a, b)
	}
	if got := localSkipDir("/src/one", true); got != "" {
		t.Errorf("--no-skip gave %q, want none", got)
	}
}
