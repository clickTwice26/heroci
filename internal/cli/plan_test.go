package cli

import (
	"strings"
	"testing"
)

func TestPlan(t *testing.T) {
	dir := writePipeline(t, goodPipeline)

	code, out, errOut := runCLI(t, dir, "plan")
	if code != ExitOK {
		t.Fatalf("exit code %d: %s", code, errOut)
	}
	for _, want := range []string{"2 job(s) in 2 stage(s)", "Stage 1\n  test", "Stage 2\n  build", "needs: test", "1. echo building"} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not contain %q:\n%s", want, out)
		}
	}
}

func TestPlanSelectedJobAndJSON(t *testing.T) {
	dir := writePipeline(t, goodPipeline)

	code, out, _ := runCLI(t, dir, "plan", "--json", "test")
	if code != ExitOK || !strings.Contains(out, `"id": "test"`) || strings.Contains(out, `"build"`) {
		t.Errorf("exit %d, output:\n%s", code, out)
	}

	code, _, errOut := runCLI(t, dir, "plan", "deploy")
	if code != ExitInvalidConfig || !strings.Contains(errOut, "HERO-E1101") {
		t.Errorf("unknown job: exit %d, stderr: %s", code, errOut)
	}
}
