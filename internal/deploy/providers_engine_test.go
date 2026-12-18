//go:build unix

package deploy

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/store"
)

// TestEngineRollsBackCompose runs the compose provider through the whole
// engine: a release whose health check fails is replaced by bringing up
// the last good release's saved files.
func TestEngineRollsBackCompose(t *testing.T) {
	e := newEngineEnv(t)
	e.engine.StateDir = t.TempDir()
	bin := filepath.Join(t.TempDir(), "docker")
	live := filepath.Join(t.TempDir(), "live")
	_ = os.WriteFile(bin, []byte("#!/bin/sh\ncase \"$*\" in *' up '*) echo \"$HERO_RELEASE\" > "+live+" ;; esac\n"), 0o700)
	t.Setenv("HERO_CONTAINER_ENGINE", bin)

	compose := func(r *Request) {
		r.Config.Provider = config.ProviderCompose
		r.Config.Files, r.Config.To = nil, ""
		r.Config.Compose = &config.Compose{Project: "shop", Files: []string{"app"}}
	}
	good := e.deploy("v1", true, compose)
	if good.State != store.DeploySuccess {
		t.Fatalf("first deploy = %+v\n%s", good, e.log.String())
	}
	firstLive, _ := os.ReadFile(live)

	bad := e.deploy("v2", false, compose)
	if bad.State != store.DeployRolledBack {
		t.Fatalf("second deploy = %+v\n%s", bad, e.log.String())
	}
	nowLive, _ := os.ReadFile(live)
	if string(nowLive) != string(firstLive) || strings.TrimSpace(string(nowLive)) == "" {
		t.Errorf("live after rollback = %q, want %q", nowLive, firstLive)
	}
	if _, err := os.Stat(filepath.Join(e.engine.StateDir, "acme%2Fapp", "prod")); err != nil {
		t.Errorf("state folder per environment: %v", err)
	}
}

// TestEngineBlueGreen runs a script deploy with the blue_green strategy
// and a Traefik file through the whole engine. Each slot is an HTTP
// server that is healthy unless its release's SHA says "bad".
func TestEngineBlueGreen(t *testing.T) {
	e := newEngineEnv(t)
	e.engine.StateDir = t.TempDir()
	slots := t.TempDir() // the script writes <slot> = the SHA it runs
	addr := map[string]string{}
	for _, name := range []string{"blue", "green"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			sha, _ := os.ReadFile(filepath.Join(slots, name))
			if len(sha) == 0 || strings.Contains(string(sha), "bad") {
				w.WriteHeader(http.StatusServiceUnavailable)
			}
		}))
		t.Cleanup(srv.Close)
		addr[name] = strings.TrimPrefix(srv.URL, "http://")
	}
	routes := filepath.Join(t.TempDir(), "web.yml")
	blueGreen := func(r *Request) {
		r.Config.Provider = config.ProviderScript
		r.Config.Files, r.Config.To = nil, ""
		r.Config.Script = &config.Script{Activate: `printf %s "$HERO_SHA" > ` + slots + `/"$HERO_SLOT"`, Rollback: "false"}
		r.Config.Health.Command = ""
		r.Config.Health.URL = "http://" + config.UpstreamVar + "/health"
		r.Config.Strategy = &config.Strategy{Type: config.StrategyBlueGreen, Blue: addr["blue"], Green: addr["green"],
			Proxy: &config.Proxy{Type: config.ProxyTraefik, File: routes, Name: "web"}}
	}

	if out := e.deploy("v1", true, blueGreen); out.State != store.DeploySuccess {
		t.Fatalf("first deploy = %+v\n%s", out, e.log.String())
	}
	if out := e.deploy("v2", true, blueGreen); out.State != store.DeploySuccess {
		t.Fatalf("second deploy = %+v\n%s", out, e.log.String())
	}
	if data, _ := os.ReadFile(routes); !strings.Contains(string(data), "url: http://"+addr["green"]) || strings.Contains(string(data), addr["blue"]) {
		t.Errorf("after v2 the proxy should send everything to green:\n%s", data)
	}

	// v3 is unhealthy: it starts in blue (replacing v1), never gets
	// traffic, and green keeps serving v2.
	if out := e.deploy("bad", true, blueGreen); out.State != store.DeployRolledBack {
		t.Fatalf("bad deploy = %+v\n%s", out, e.log.String())
	}
	if data, _ := os.ReadFile(routes); !strings.Contains(string(data), "url: http://"+addr["green"]) || strings.Contains(string(data), addr["blue"]) {
		t.Errorf("after the bad deploy the proxy should still send everything to green:\n%s", data)
	}
	if green, _ := os.ReadFile(filepath.Join(slots, "green")); string(green) != "sha-v2" {
		t.Errorf("green runs %q, want sha-v2", green)
	}
}
