//go:build linux

// Package systemd tests heroci as installed: the real unit, its sandbox,
// and a deploy to the server heroci runs on.
//
// It creates users, writes to /etc and /srv and starts services, so it
// runs only as root on a throwaway machine of GitHub Actions. Do not run
// it, or a container with systemd in it, on your own computer.
package systemd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/contrib"
)

const serverYML = `version: 1
listen: 127.0.0.1:8080
data_dir: /var/lib/hero
repos:
  acme/app:
    clone_url: /srv/git/app
    webhook_secret_file: /etc/hero/webhook.secret
`

const heroYML = `version: 1
jobs:
  build:
    steps:
      - run: test -s VERSION
deploy:
  production:
    provider: release
    files: [app.sh, VERSION]
    to: /srv/myapp
    restart: hero app restart myapp
    health: { command: grep -q ^good /run/myapp/version, timeout: 10s, stable_for: 1s }
`

// The app runs as its own user, not hero's, as apps do.
const appUnit = `[Service]
User=myapp
RuntimeDirectory=myapp
ExecStart=/bin/sh /srv/myapp/current/app.sh
`

const appScript = "cat /srv/myapp/current/VERSION > /run/myapp/version\nexec sleep infinity\n"

func TestDeployToTheSameServer(t *testing.T) {
	install(t)

	commit(t, "good 1")
	if out, err := deploy(); err == nil || !strings.Contains(out, "sudo hero app allow") {
		t.Fatalf("a deploy nobody allowed: err %v, want one that says what to run:\n%s", err, out)
	}

	must(t, "hero", "app", "allow", "myapp", "--to", "/srv/myapp")
	if out, err := deploy(); err != nil {
		t.Fatalf("first deploy: %v\n%s\n%s", err, out, journal())
	}
	wantRunning(t, "good 1")
	if out, err := run("runuser", "-u", "nobody", "--", "cat", "/srv/myapp/current/VERSION"); err == nil {
		t.Errorf("another user can read the release: %s", out)
	}

	commit(t, "bad 2")
	if out, err := deploy(); err == nil || !strings.Contains(out, "rolled back") {
		t.Fatalf("a bad release: err %v, want a rollback:\n%s\n%s", err, out, journal())
	}
	wantRunning(t, "good 1")

	must(t, "hero", "app", "allow", "myapp", "--to", "/srv/myapp") // again: harmless
	commit(t, "good 3")
	if out, err := deploy(); err != nil {
		t.Fatalf("deploy after a rollback: %v\n%s\n%s", err, out, journal())
	}
	wantRunning(t, "good 3")

	// Only hero may use the restart socket.
	if out, err := run("runuser", "-u", "nobody", "--", "hero", "app", "restart", "myapp"); err == nil {
		t.Errorf("another user restarted the app: %s", out)
	}
}

var installed bool

// install does what docs/server.md says, with the hero binary in HERO_BIN,
// once for all tests.
func install(t *testing.T) {
	t.Helper()
	if os.Getenv("HERO_TEST_SYSTEMD") == "" || os.Getenv("GITHUB_ACTIONS") == "" || os.Geteuid() != 0 {
		t.Skip("changes the whole machine: runs only in heroci's CI")
	}
	if installed {
		return
	}
	installed = true
	must(t, "install", "-m", "0755", os.Getenv("HERO_BIN"), "/usr/local/bin/hero")
	must(t, "useradd", "--system", "--home", "/var/lib/hero", "--shell", "/usr/sbin/nologin", "--groups", "docker", "hero")
	must(t, "useradd", "--system", "--shell", "/usr/sbin/nologin", "myapp")
	must(t, "install", "-d", "-o", "hero", "-g", "hero", "-m", "0750", "/etc/hero", "/var/lib/hero", "/srv/git/app")
	write(t, "/etc/hero/server.yml", serverYML, 0o644)
	write(t, "/etc/hero/webhook.secret", "systemd-test-0123456789", 0o600)
	must(t, "chown", "hero:", "/etc/hero/webhook.secret")
	write(t, "/usr/local/bin/hero-test-ssh", "#!/bin/sh\nexec hero rpc\n", 0o755)
	write(t, "/etc/systemd/system/hero.service", contrib.SystemdUnit, 0o644)
	write(t, "/etc/systemd/system/myapp.service", appUnit, 0o644)
	must(t, "runuser", "-u", "hero", "--", "git", "init", "-q", "-b", "main", "/srv/git/app")
	must(t, "systemctl", "daemon-reload")
	must(t, "systemctl", "start", "hero")
}

// commit puts a version of the app on main.
func commit(t *testing.T, version string) {
	t.Helper()
	commitFiles(t, version, map[string]string{"hero.yml": heroYML, "app.sh": appScript, "VERSION": version + "\n"})
}

func commitFiles(t *testing.T, message string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		write(t, filepath.Join("/srv/git/app", name), content, 0o644)
	}
	must(t, "chown", "-R", "hero:", "/srv/git/app")
	git := []string{"-u", "hero", "--", "git", "-C", "/srv/git/app", "-c", "user.name=t", "-c", "user.email=t@example.com"}
	must(t, "runuser", append(git, "add", ".")...)
	must(t, "runuser", append(git, "commit", "-q", "-m", message)...)
}

// deploy runs the pipeline of main on the server and waits for its end.
func deploy() (string, error) {
	return run("runuser", "-u", "hero", "--", "env", "HOME=/var/lib/hero", "HERO_SERVER=hero@localhost", "HERO_SSH=/usr/local/bin/hero-test-ssh",
		"hero", "run", "--remote", "--repo", "acme/app", "--branch", "main")
}

func wantRunning(t *testing.T, version string) {
	t.Helper()
	got, err := os.ReadFile("/run/myapp/version")
	if err != nil || strings.TrimSpace(string(got)) != version {
		t.Fatalf("running %q (%v), want %q\n%s", got, err, version, journal())
	}
}

func journal() string {
	out, _ := run("journalctl", "--no-pager", "-n", "60", "-u", "hero", "-u", "myapp", "-u", "hero-restart-myapp*", "-u", "hero-proxy-*", "-u", "nginx")
	return out
}

func run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err
}

func must(t *testing.T, name string, args ...string) {
	t.Helper()
	if out, err := run(name, args...); err != nil {
		t.Fatalf("%s %v: %v\n%s\n%s", name, args, err, out, journal())
	}
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil { // whatever the umask
		t.Fatal(err)
	}
}
