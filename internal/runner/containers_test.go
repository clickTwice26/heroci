//go:build unix

package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/container"
	"github.com/clickTwice26/heroci/internal/pipeline"
)

// fakeDocker logs its calls and, for exec, runs the script on the host,
// as if the container shared the machine.
func fakeDocker(t *testing.T, failRun bool) (*container.Engine, string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	fail := ""
	if failRun {
		fail = "exit 1"
	}
	script := `#!/bin/sh
echo "$*" >> ` + log + `
case "$1" in
  network) [ "$2" = create ] && echo "$5" ;;
  run) ` + fail + `
       case "$*" in *network-alias*) echo svc-id ;; *) echo job-id ;; esac ;;
  port) echo 127.0.0.1:49153 ;;
  exec) for last; do :; done
        [ "$3" = "sh" ] && exit 0   # a health check
        exec sh -e -c "$last" ;;
esac
`
	bin := filepath.Join(dir, "docker")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return &container.Engine{Bin: bin, Owner: "test"}, log
}

func containerJob(image string) *pipeline.Job {
	return &pipeline.Job{
		ID: "test", Name: "test", Timeout: time.Minute, Container: image,
		Services: []pipeline.Service{{Name: "db", Image: "postgres:17", Ports: []int{5432}, Health: "pg_isready"}},
		Steps:    []pipeline.Step{step("where", "echo $HERO_SERVICE_DB_HOST:$HERO_SERVICE_DB_PORT > where")},
	}
}

func TestJobInContainerWithService(t *testing.T) {
	for _, tt := range []struct{ image, want string }{
		{"golang:1.27", "db:5432"}, // steps in the job container reach the service by name
		{"", "127.0.0.1:49153"},    // host steps reach its published port
	} {
		var out bytes.Buffer
		opts := testOptions(t, &out)
		engine, log := fakeDocker(t, false)
		opts.Engine = engine

		status, err := runJob(context.Background(), containerJob(tt.image), opts)
		if status != Success {
			t.Fatalf("image %q: status %v, %v\n%s", tt.image, status, err, out.String())
		}
		got, _ := os.ReadFile(filepath.Join(opts.Dir, "where"))
		if strings.TrimSpace(string(got)) != tt.want {
			t.Errorf("image %q: service at %q, want %q", tt.image, got, tt.want)
		}
		data, _ := os.ReadFile(log)
		calls := string(data)
		if !strings.Contains(calls, "rm --force svc-id") || !strings.Contains(calls, "network rm hero-test-") {
			t.Errorf("image %q: not cleaned up:\n%s", tt.image, calls)
		}
		if tt.image != "" && !strings.Contains(calls, "exec --interactive=false --workdir "+opts.Dir) {
			t.Errorf("step did not run in the container:\n%s", calls)
		}
	}
}

func TestContainerStartFailureCleansUp(t *testing.T) {
	var out bytes.Buffer
	opts := testOptions(t, &out)
	engine, log := fakeDocker(t, true)
	opts.Engine = engine

	if status, _ := runJob(context.Background(), containerJob("golang:1.27"), opts); status != Failed {
		t.Errorf("status = %v, want failed", status)
	}
	if data, _ := os.ReadFile(log); !strings.Contains(string(data), "network rm") {
		t.Errorf("network left behind:\n%s", data)
	}
}

// TestRealEngine runs a job in a real container with a real service. It
// pulls images, so it runs only with HERO_TEST_CONTAINERS=1.
func TestRealEngine(t *testing.T) {
	if os.Getenv("HERO_TEST_CONTAINERS") != "1" {
		t.Skip("set HERO_TEST_CONTAINERS=1 to run against docker or podman")
	}
	var out bytes.Buffer
	opts := testOptions(t, &out)
	job := &pipeline.Job{
		ID: "real", Name: "real", Timeout: 5 * time.Minute, Container: "alpine:3",
		Services: []pipeline.Service{{Name: "web", Image: "nginx:alpine", Ports: []int{80}, Health: "wget -q -O /dev/null http://127.0.0.1/"}},
		Steps:    []pipeline.Step{step("fetch", "wget -q -O page http://$HERO_SERVICE_WEB_HOST/ && grep -q nginx page && touch ok")},
	}
	if status, err := runJob(context.Background(), job, opts); status != Success {
		t.Fatalf("status %v, %v\n%s", status, err, out.String())
	}
	if _, err := os.Stat(filepath.Join(opts.Dir, "ok")); err != nil {
		t.Errorf("step did not write to the workspace: %v", err)
	}
}
