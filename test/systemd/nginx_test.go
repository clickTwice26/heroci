//go:build linux

package systemd

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

const nginxYML = `version: 1
jobs:
  build:
    steps:
      - run: test -s VERSION
deploy:
  web:
    provider: docker
    docker: { name: web, port: 8080 }
    health: { url: "http://${HERO_UPSTREAM}/health", timeout: 20s, stable_for: 1s }
    strategy:
      type: canary
      blue: 127.0.0.1:8181
      green: 127.0.0.1:8182
      steps: [50]
      step_time: 2s
      proxy: { type: nginx, name: web }
`

// The image is this test binary, which serves the app when APP is set.
const dockerfile = "FROM scratch\nCOPY app VERSION /\nENV APP=1\nCMD [\"/app\"]\n"

const site = "server {\n  listen 127.0.0.1:8088;\n  location / { proxy_pass http://web; }\n}\n"

func TestMain(m *testing.M) {
	if os.Getenv("APP") != "" {
		serveApp()
		return
	}
	os.Exit(m.Run())
}

// serveApp answers with its version, and is unhealthy when that is bad.
func serveApp() {
	version, _ := os.ReadFile("/VERSION")
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" && strings.HasPrefix(string(version), "bad") {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_, _ = w.Write(version)
	})
	srv := &http.Server{Addr: ":8080", Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	fmt.Println(srv.ListenAndServe())
}

// TestNginxRollout moves real nginx between two containers, from inside
// hero serve's sandbox.
func TestNginxRollout(t *testing.T) {
	install(t)
	version := func(v string) {
		commitFiles(t, v, map[string]string{"hero.yml": nginxYML, "Dockerfile": dockerfile, "VERSION": v + "\n"})
	}
	must(t, "cp", os.Args[0], "/srv/git/app/app")

	version("good 1")
	if out, err := deploy(); err == nil || !strings.Contains(out, "sudo hero proxy allow web --type nginx") {
		t.Fatalf("a proxy nobody allowed: err %v, want one that says what to run:\n%s", err, out)
	}
	must(t, "hero", "proxy", "allow", "web", "--type", "nginx")
	if out, err := deploy(); err != nil {
		t.Fatalf("first deploy: %v\n%s\n%s", err, out, journal())
	}
	write(t, "/etc/nginx/conf.d/site.conf", site, 0o644)
	must(t, "systemctl", "reload-or-restart", "nginx")
	wantServed(t, "good 1")

	stop := watch(t)
	version("bad 2")
	if out, err := deploy(); err == nil {
		t.Fatalf("a bad release went live:\n%s", out)
	}
	wantServed(t, "good 1")
	version("good 3")
	if out, err := deploy(); err != nil {
		t.Fatalf("second deploy: %v\n%s\n%s", err, out, journal())
	}
	wantServed(t, "good 3")
	stop()
}

func get() (string, error) {
	client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get("http://127.0.0.1:8088/")
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("%s", resp.Status)
	}
	return strings.TrimSpace(string(body)), err
}

// wantServed waits until nginx's old workers are gone and only version is
// served.
func wantServed(t *testing.T, version string) {
	t.Helper()
	var got string
	var err error
	for same, deadline := 0, time.Now().Add(15*time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if got, err = get(); err != nil || got != version {
			same = 0
		} else if same++; same == 10 {
			return
		}
	}
	t.Fatalf("serving %q (%v), want %q\n%s", got, err, version, journal())
}

// watch requests the app all the time; stop fails the test if any request
// failed or reached a bad release.
func watch(t *testing.T) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	total, failed := 0, []string{}
	wg.Go(func() {
		for ; ctx.Err() == nil; time.Sleep(5 * time.Millisecond) {
			total++
			if got, err := get(); err != nil || strings.HasPrefix(got, "bad") {
				failed = append(failed, fmt.Sprintf("%q %v", got, err))
			}
		}
	})
	return func() {
		cancel()
		wg.Wait()
		t.Logf("%d requests during the deploys, %d failed", total, len(failed))
		if len(failed) > 0 {
			t.Errorf("failed requests: %v", failed[:min(len(failed), 5)])
		}
	}
}
