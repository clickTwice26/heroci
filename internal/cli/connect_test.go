//go:build linux

package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/contrib"
	"github.com/clickTwice26/heroci/internal/server"
)

// fakeServer runs commands "on the server" locally, except sudo, which it
// records together with a copy of the uploaded files.
func fakeConnectSSH(t *testing.T) (ssh, log, captured string) {
	t.Helper()
	dir := t.TempDir()
	ssh, log, captured = filepath.Join(dir, "ssh"), filepath.Join(dir, "log"), filepath.Join(dir, "captured")
	script := `#!/bin/sh
while [ "$1" = -T ] || [ "$1" = -t ] || [ "$1" = -o ]; do
	[ "$1" = -o ] && shift
	shift
done
shift # the host
echo "$*" >>` + log + `
case "$1" in
uname) echo "Linux $(uname -m)" ;;
sudo) cp -r "$(dirname "$3")" ` + captured + ` ;;
*) sh -c "$*" ;;
esac
`
	if err := os.WriteFile(ssh, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return ssh, log, captured
}

func connectCLI(t *testing.T, ssh, answer string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	app := &App{Version: "test", Dir: t.TempDir(), Stdout: &out, Stderr: &errOut, Stdin: strings.NewReader(answer),
		Getenv: func(k string) string { return map[string]string{"HERO_SSH": ssh}[k] }}
	code := app.Run(context.Background(), append([]string{"connect"}, args...))
	return code, out.String(), errOut.String()
}

func TestConnectInstalls(t *testing.T) {
	ssh, log, captured := fakeConnectSSH(t)
	code, out, errOut := connectCLI(t, ssh, "y\n", "--repo", "acme/app", "alice@ci")
	if code != ExitOK {
		t.Fatalf("exit %d:\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out, "1. install") || !strings.Contains(out, "hero doctor --server alice@ci") {
		t.Errorf("output:\n%s", out)
	}
	calls, _ := os.ReadFile(log)
	if !strings.Contains(string(calls), "sudo sh ") || !strings.Contains(string(calls), "/etc/hero/acme-app.secret") || !strings.Contains(string(calls), "rm -rf") {
		t.Errorf("calls:\n%s", calls)
	}
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(captured, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if read("install.sh") != connectScript || read("hero.service") != contrib.SystemdUnit {
		t.Error("script or unit not uploaded as is")
	}
	self, _ := os.Executable()
	if want, _ := os.ReadFile(self); read("hero") != string(want) {
		t.Error("binary not uploaded")
	}
	cfg, err := server.ParseLoose([]byte(read("server.yml")))
	if err != nil || cfg.Repos["acme/app"] == nil || cfg.Repos["acme/app"].CloneURL != "https://github.com/acme/app.git" {
		t.Errorf("server.yml: %v\n%s", err, read("server.yml"))
	}
}

func TestConnectChangesNothingWithoutYes(t *testing.T) {
	ssh, log, _ := fakeConnectSSH(t)
	code, out, _ := connectCLI(t, ssh, "\n", "--repo", "acme/app", "alice@ci")
	if code == ExitOK || !strings.Contains(out, "Continue?") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	if calls, _ := os.ReadFile(log); strings.TrimSpace(string(calls)) != "uname -sm" {
		t.Errorf("changed the server:\n%s", calls)
	}
}

func TestConnectRefuses(t *testing.T) {
	ssh, _, _ := fakeConnectSSH(t)
	for _, args := range [][]string{{"--repo", "acme/app", "-oProxyCommand=x"}, {"--repo", "not a repo", "h"}, {"--repo", "acme/app"}} {
		if code, _, _ := connectCLI(t, ssh, "y\n", args...); code != ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

func TestSameBinary(t *testing.T) {
	if _, err := sameBinary("Darwin arm64"); err == nil {
		t.Error("accepted macOS")
	}
	if _, err := sameBinary("Linux riscv64"); err == nil || !strings.Contains(err.Error(), "--binary") {
		t.Errorf("other CPU: %v", err)
	}
}

func TestConnectScriptIsValidShell(t *testing.T) {
	cmd := exec.Command("sh", "-n")
	cmd.Stdin = strings.NewReader(connectScript)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("sh -n: %v\n%s", err, out)
	}
}
