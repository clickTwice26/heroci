package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/doctor"
	"github.com/clickTwice26/heroci/internal/errcode"
)

func TestDoctorRemote(t *testing.T) {
	answer := []doctor.Check{doctor.Okf("database", "intact"), doctor.Failf("disk", "free space", "full")}
	target := fakeServer(t, withHello(func(_ context.Context, method string, _ json.RawMessage, _ func(any) error) (any, error) {
		if method == "doctor" {
			return answer, nil
		}
		return nil, errcode.New(errcode.UnsupportedRequest, "no")
	}))
	code, out, _ := remoteCLI(t, map[string]string{"HERO_SERVER": target}, "doctor")
	if code != ExitFailure || !strings.Contains(out, "✓ connection") || !strings.Contains(out, "✗ disk") || !strings.Contains(out, "→ free space") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "versions") {
		t.Errorf("no version check:\n%s", out)
	}
}

func TestDoctorRemoteOldServer(t *testing.T) {
	target := fakeServer(t, withHello(func(context.Context, string, json.RawMessage, func(any) error) (any, error) {
		return nil, errcode.New(errcode.UnsupportedRequest, "no")
	}))
	code, out, _ := remoteCLI(t, map[string]string{"HERO_SERVER": target}, "doctor", "--json")
	var checks []doctor.Check
	if err := json.Unmarshal([]byte(out), &checks); err != nil || code != ExitOK {
		t.Fatalf("exit %d, %v:\n%s", code, err, out)
	}
	if last := checks[len(checks)-1]; last.Status != doctor.Warn || !strings.Contains(last.Fix, "upgrade") {
		t.Errorf("last = %+v", last)
	}
}

func TestDoctorUnreachableServer(t *testing.T) {
	code, out, _ := remoteCLI(t, map[string]string{"HERO_SERVER": "unix:/nonexistent/hero.sock"}, "doctor")
	if code != ExitFailure || !strings.Contains(out, "✗ connection") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestDoctorProject(t *testing.T) {
	code, out, _ := runCLI(t, writePipeline(t, goodPipeline), "doctor")
	if code != ExitOK || !strings.Contains(out, "✓ hero.yml") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}
