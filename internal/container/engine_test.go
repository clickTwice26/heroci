//go:build unix

package container

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeEngine is a shell script that logs each call (and the value of
// DB_PASSWORD it sees) and answers like docker would.
func fakeEngine(t *testing.T) (*Engine, string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := `#!/bin/sh
echo "$* | DB_PASSWORD=$DB_PASSWORD" >> ` + log + `
case "$1" in
  run) echo c0ffee ;;
  port) echo 127.0.0.1:49153 ;;
  exec) [ -f ` + dir + `/healthy ] || { touch ` + dir + `/healthy; exit 1; } ;;
  ps) echo "a1 b2" ;;
  network) [ "$2" = ls ] && echo n1 ;;
esac
exit 0
`
	bin := filepath.Join(dir, "docker")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return &Engine{Bin: bin, Owner: "test"}, log
}

func calls(t *testing.T, log string) string {
	t.Helper()
	data, _ := os.ReadFile(log)
	return string(data)
}

func TestServiceLifecycle(t *testing.T) {
	ctx := context.Background()
	e, log := fakeEngine(t)

	id, err := e.StartService(ctx, Service{Name: "db", Image: "postgres:17", Network: "net1",
		Env: map[string]string{"DB_PASSWORD": "s3cret"}, Ports: []int{5432}})
	if err != nil || id != "c0ffee" {
		t.Fatalf("StartService = %q, %v", id, err)
	}
	got := calls(t, log)
	if strings.Contains(strings.Split(got, " | ")[0], "s3cret") {
		t.Errorf("secret value on the command line: %s", got)
	}
	for _, want := range []string{"--network-alias db", "--publish 127.0.0.1::5432", "-e DB_PASSWORD", "DB_PASSWORD=s3cret", "--label dev.heroci.owner=test"} {
		if !strings.Contains(got, want) {
			t.Errorf("call lacks %q:\n%s", want, got)
		}
	}

	if port, err := e.HostPort(ctx, id, 5432); err != nil || port != "49153" {
		t.Errorf("HostPort = %q, %v", port, err)
	}
	if err := e.WaitHealthy(ctx, id, "pg_isready", 5*time.Second, 10*time.Millisecond); err != nil {
		t.Errorf("WaitHealthy: %v", err)
	}
	if err := e.RemoveOwned(ctx); err != nil {
		t.Fatal(err)
	}
	if got := calls(t, log); !strings.Contains(got, "rm --force a1 b2") || !strings.Contains(got, "network rm n1") {
		t.Errorf("RemoveOwned calls:\n%s", got)
	}
}

func TestJobContainerAndExec(t *testing.T) {
	e, log := fakeEngine(t)
	if _, err := e.StartJob(context.Background(), Job{Name: "test", Image: "golang:1.27", Network: "n", Workspace: "/w/1", User: "1000:1000"}); err != nil {
		t.Fatal(err)
	}
	got := calls(t, log)
	for _, want := range []string{"--volume /w/1:/w/1", "--workdir /w/1", "--user 1000:1000", "--entrypoint sleep", "golang:1.27 2147483647"} {
		if !strings.Contains(got, want) {
			t.Errorf("StartJob lacks %q:\n%s", want, got)
		}
	}
	args := strings.Join(e.ExecArgs("c0ffee", "/w/1/sub", []string{"CI", "TOKEN"}, "make test"), " ")
	if !strings.HasSuffix(args, "exec --interactive=false --workdir /w/1/sub --env CI --env TOKEN c0ffee sh -e -c make test") {
		t.Errorf("ExecArgs = %s", args)
	}
}

func TestDetect(t *testing.T) {
	e, err := Detect(func(k string) string {
		if k == "HERO_CONTAINER_ENGINE" {
			return "/opt/podman"
		}
		return ""
	}, "o")
	if err != nil || e.Bin != "/opt/podman" {
		t.Errorf("Detect = %+v, %v", e, err)
	}
}

func TestClientEnv(t *testing.T) {
	got := ClientEnv([]string{"DOCKER_HOST=tcp://x", "PATH=/bin", "XDG_RUNTIME_DIR=/run/user/1", "AWS_SECRET=x"})
	if strings.Join(got, ",") != "DOCKER_HOST=tcp://x,XDG_RUNTIME_DIR=/run/user/1" {
		t.Errorf("ClientEnv = %v", got)
	}
}

func TestActionArgs(t *testing.T) {
	e := &Engine{Bin: "docker", Owner: "hero"}
	got := strings.Join(e.ActionArgs(Action{
		Image: "alpine:3", Entrypoint: "/run.sh", Args: []string{"a b", "c"}, Workdir: "/github/workspace",
		Mounts:  map[string]string{"/ws": "/github/workspace", "/f": "/github/file_commands"},
		EnvKeys: []string{"INPUT_X", "CI"}, User: "1000:1000",
	}), " ")
	want := "docker run --rm --interactive=false --label " + OwnerLabel + "=hero --workdir /github/workspace" +
		" --volume /f:/github/file_commands --volume /ws:/github/workspace --user 1000:1000" +
		" --env CI --env INPUT_X --entrypoint /run.sh alpine:3 a b c"
	if got != want {
		t.Errorf("ActionArgs =\n%s\nwant\n%s", got, want)
	}
	if got := strings.Join(e.BuildArgs("t", "/a/Dockerfile", "/a"), " "); !strings.HasSuffix(got, "--tag t --file /a/Dockerfile /a") {
		t.Errorf("BuildArgs = %s", got)
	}
}
