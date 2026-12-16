package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
)

func TestSecretsCommand(t *testing.T) {
	var mu sync.Mutex
	var got []server.SecretParams
	target := fakeServer(t, withHello(func(_ context.Context, method string, params json.RawMessage, _ func(any) error) (any, error) {
		var p server.SecretParams
		_ = json.Unmarshal(params, &p)
		mu.Lock()
		got = append(got, p)
		mu.Unlock()
		switch method {
		case "secrets.list":
			return []store.SecretInfo{{Repo: "acme/app", Name: "DB_URL", UpdatedBy: "cli"}}, nil
		case "secrets.delete":
			return server.SecretDeleted{Deleted: p.Name == "DB_URL"}, nil
		}
		return nil, nil
	}))
	run := func(stdin string, args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		app := &App{Dir: t.TempDir(), Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut,
			Getenv: func(k string) string { return map[string]string{"HERO_SERVER": target}[k] }}
		return app.Run(context.Background(), args), out.String(), errOut.String()
	}

	if code, out, errOut := run("postgres://x\n", "secrets", "--repo", "acme/app", "set", "DB_URL"); code != 0 || !strings.Contains(out, "set") {
		t.Fatalf("set: %d %s %s", code, out, errOut)
	}
	if last := got[len(got)-1]; last.Value != "postgres://x" || last.Name != "DB_URL" {
		t.Errorf("sent %+v", last)
	}
	if code, out, _ := run("", "secrets", "--repo", "acme/app"); code != 0 || !strings.Contains(out, "DB_URL") {
		t.Errorf("list: %d %s", code, out)
	}
	if code, _, _ := run("", "secrets", "--repo", "acme/app", "rm", "NOPE"); code != ExitUsage {
		t.Errorf("rm of a missing secret: exit %d", code)
	}
	if code, _, errOut := run("", "secrets", "--repo", "acme/app", "set", "X"); code != ExitUsage || !strings.Contains(errOut, "no value on stdin") {
		t.Errorf("set without a value: %d %s", code, errOut)
	}
	if code, _, _ := run("v", "secrets", "--repo", "acme/app", "set", "X", "value-on-argv"); code != ExitUsage {
		t.Errorf("value on the command line accepted: exit %d", code)
	}
}

func TestKeygen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.key")
	if code, out, errOut := runCLI(t, t.TempDir(), "keygen", path); code != 0 || !strings.Contains(out, "keep a copy") {
		t.Fatalf("keygen: %d %s %s", code, out, errOut)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("key file: %v %v", info, err)
	}
	if code, _, _ := runCLI(t, t.TempDir(), "keygen", path); code == 0 {
		t.Error("keygen overwrote a key")
	}
}
