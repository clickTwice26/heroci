//go:build unix

package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
)

func compareServer(t *testing.T) string {
	t.Helper()
	return fakeServer(t, withHello(func(_ context.Context, method string, params json.RawMessage, _ func(any) error) (any, error) {
		var p server.CompareParams
		_ = json.Unmarshal(params, &p)
		if method != "runs.compare" || p.Repo != "acme/app" || p.Limit != 5 {
			return nil, errcode.New(errcode.UnsupportedRequest, "no")
		}
		return []server.Comparison{
			{SHA: "abc1234def", Ref: "main", Hero: sampleRun, Agree: "no",
				GitHub: server.ActionsResult{State: "success", Jobs: 2, Seconds: 150}},
			{SHA: "fed4321cba", Ref: "dev", Hero: sampleRun, Agree: "",
				GitHub: server.ActionsResult{State: "unknown", Error: "GitHub API: 502 Bad Gateway"}},
		}, nil
	}))
}

func TestCompare(t *testing.T) {
	env := map[string]string{"HERO_SERVER": compareServer(t)}
	code, out, errOut := remoteCLI(t, env, "compare", "--repo", "acme/app", "--limit", "5")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"GITHUB ACTIONS", "abc1234", "#42 failed", "1m12s", "success", "2m30s", "NO", "0 commit(s) agree, 1 differ", "hero logs"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(errOut, "fed4321: could not read GitHub Actions' result: GitHub API: 502") {
		t.Errorf("stderr: %s", errOut)
	}

	_, out, _ = remoteCLI(t, env, "compare", "--repo", "acme/app", "--limit", "5", "--json")
	var rows []server.Comparison
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 2 {
		t.Errorf("json = %s (%v)", out, err)
	}
}

func TestCompareNeedsARepo(t *testing.T) {
	code, _, errOut := runCLI(t, t.TempDir(), "compare")
	if code != ExitUsage || !strings.Contains(errOut, "--repo") {
		t.Errorf("exit %d: %s", code, errOut)
	}
}
