package deploy

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/proxy"
)

// slotFake is a slotProvider whose two slots really listen: a slot's
// /health answers 200 while its release is healthy. Releases named
// "bad-..." never are; "dies-..." only for their first 7 probes.
type slotFake struct {
	mu      sync.Mutex
	running map[string]string // slot name → release
	probes  map[string]int
	started []string
}

func (f *slotFake) serve(t *testing.T, name string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		r := f.running[name]
		f.probes[r]++
		if r == "" || strings.HasPrefix(r, "bad-") || (strings.HasPrefix(r, "dies-") && f.probes[r] > 7) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}), ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return ln.Addr().String()
}

func (f *slotFake) StartSlot(_ context.Context, r Release, s slot) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running[s.Name] = r.ID
	f.started = append(f.started, s.Name+"="+r.ID)
	return nil
}
func (f *slotFake) Prepare(_ context.Context, r Release) (string, error) { return r.Source, nil }
func (f *slotFake) Activate(context.Context, Release) error              { return nil }
func (f *slotFake) Rollback(context.Context, Release) error              { return nil }
func (f *slotFake) Cleanup(context.Context, []string) error              { return nil }

// routes records every Route call as "blue:90,green:10".
type routes struct{ got []string }

func (r *routes) Route(_ context.Context, backends []proxy.Backend) error {
	var parts []string
	for _, b := range backends {
		parts = append(parts, fmt.Sprintf("%s:%d", b.Name, b.Weight))
	}
	r.got = append(r.got, strings.Join(parts, ","))
	return nil
}

func strategySetup(t *testing.T, kind string) (*strategyProvider, *slotFake, *routes) {
	t.Helper()
	fake := &slotFake{running: map[string]string{}, probes: map[string]int{}}
	c := &config.Deploy{
		Health: &config.Health{URL: "http://" + config.UpstreamVar + "/health", Timeout: config.Duration(300 * time.Millisecond),
			StableFor: config.Duration(20 * time.Millisecond), Interval: config.Duration(5 * time.Millisecond)},
		Strategy: &config.Strategy{Type: kind, Blue: fake.serve(t, "blue"), Green: fake.serve(t, "green"),
			StepTime: config.Duration(30 * time.Millisecond), Proxy: &config.Proxy{Type: config.ProxyTraefik}},
	}
	p := newStrategyProvider(c, fake, shell{}, t.TempDir())
	r := &routes{}
	p.router = r
	return p, fake, r
}

func deployRelease(t *testing.T, p *strategyProvider, id string) error {
	t.Helper()
	r := Release{ID: id}
	if _, err := p.Prepare(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	return p.Activate(context.Background(), r)
}

func TestBlueGreen(t *testing.T) {
	ctx := context.Background()
	p, fake, r := strategySetup(t, config.StrategyBlueGreen)
	if err := deployRelease(t, p, "a"); err != nil {
		t.Fatal(err)
	}
	if err := deployRelease(t, p, "b"); err != nil {
		t.Fatal(err)
	}
	if got := p.Upstream(); got != p.slots[1].Addr {
		t.Errorf("Upstream = %s, want green's %s", got, p.slots[1].Addr)
	}
	// The old release still runs in blue: rolling back is a switch.
	if err := p.Rollback(ctx, Release{ID: "a"}); err != nil {
		t.Fatal(err)
	}
	if want := "blue=a,green=b"; strings.Join(fake.started, ",") != want {
		t.Errorf("started %v, want %s", fake.started, want)
	}
	if want := "blue:100 green:100 blue:100"; strings.Join(r.got, " ") != want {
		t.Errorf("routes %v, want %s", r.got, want)
	}

	// An unhealthy release never gets traffic.
	err := deployRelease(t, p, "bad-c")
	if err == nil || !strings.Contains(err.Error(), "green slot") {
		t.Fatalf("Activate(bad) = %v", err)
	}
	if len(r.got) != 3 {
		t.Errorf("an unhealthy release was routed: %v", r.got)
	}
}

func TestCanary(t *testing.T) {
	p, _, r := strategySetup(t, config.StrategyCanary)
	if err := deployRelease(t, p, "a"); err != nil {
		t.Fatal(err)
	}
	if err := deployRelease(t, p, "b"); err != nil {
		t.Fatal(err)
	}
	// The first deploy has nothing to share traffic with.
	if want := "blue:100 blue:90,green:10 blue:50,green:50 green:100"; strings.Join(r.got, " ") != want {
		t.Errorf("routes %v, want %s", r.got, want)
	}

	// A canary that fails while it takes traffic is rolled back.
	err := deployRelease(t, p, "dies-c")
	if err == nil || !strings.Contains(err.Error(), "canary at ") {
		t.Fatalf("Activate(dies) = %v", err)
	}
	if err := p.Rollback(context.Background(), Release{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	if last := r.got[len(r.got)-1]; last != "green:100" {
		t.Errorf("after rollback the traffic goes to %s", last)
	}
}

// Rolling back to a release no slot runs any more starts it again.
func TestRollbackRestartsAGoneRelease(t *testing.T) {
	p, fake, r := strategySetup(t, config.StrategyBlueGreen)
	for _, id := range []string{"a", "b", "c"} {
		if err := deployRelease(t, p, id); err != nil {
			t.Fatal(err)
		}
	}
	// a was in blue, then c replaced it; c is live in blue, b in green.
	if err := p.Rollback(context.Background(), Release{ID: "a"}); err != nil {
		t.Fatal(err)
	}
	if last := fake.started[len(fake.started)-1]; last != "green=a" {
		t.Errorf("restarted %s, want a in green (not the live slot)", last)
	}
	if last := r.got[len(r.got)-1]; last != "green:100" {
		t.Errorf("routed %s", last)
	}
}

func TestStrategyNeedsState(t *testing.T) {
	p, _, _ := strategySetup(t, config.StrategyBlueGreen)
	p.state = ""
	if _, err := p.Prepare(context.Background(), Release{ID: "a"}); err == nil {
		t.Error("Prepare without a state folder succeeded")
	}
}
