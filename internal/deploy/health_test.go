package deploy

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
)

func fast(h config.Health) *config.Health {
	h.Interval = config.Duration(5 * time.Millisecond)
	h.Timeout = config.Duration(300 * time.Millisecond)
	h.StableFor = config.Duration(30 * time.Millisecond)
	return &h
}

func TestHealthHTTP(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 3 { // starting up
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	if err := newHealthCheck(fast(config.Health{URL: srv.URL}), "", nil).wait(context.Background()); err != nil {
		t.Errorf("healthy service: %v", err)
	}
}

func TestHealthNeverHealthy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	err := newHealthCheck(fast(config.Health{URL: srv.URL}), "", nil).wait(context.Background())
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Errorf("err = %v", err)
	}
}

func TestHealthMustStayHealthy(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) > 2 { // up for a moment, then crashes
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer srv.Close()
	err := newHealthCheck(fast(config.Health{URL: srv.URL}), "", nil).wait(context.Background())
	if err == nil || !strings.Contains(err.Error(), "became unhealthy") {
		t.Errorf("err = %v", err)
	}
}

func TestHealthTCPAndCommand(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	if err := newHealthCheck(fast(config.Health{TCP: l.Addr().String()}), "", nil).wait(context.Background()); err != nil {
		t.Errorf("tcp: %v", err)
	}
	env := []string{"PATH=" + os.Getenv("PATH"), "WANT=yes"}
	if err := newHealthCheck(fast(config.Health{Command: `test "$WANT" = yes`}), t.TempDir(), env).wait(context.Background()); err != nil {
		t.Errorf("command with env: %v", err)
	}
	if err := newHealthCheck(fast(config.Health{Command: "exit 3"}), t.TempDir(), nil).wait(context.Background()); err == nil {
		t.Error("command exit 3 was healthy")
	}
}

func TestSlotHealthCheck(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	h := &config.Health{TCP: config.UpstreamVar, Timeout: config.Duration(time.Second), StableFor: 1, Interval: config.Duration(time.Millisecond)}
	if err := slotHealthCheck(h, "", nil, ln.Addr().String()).wait(context.Background()); err != nil {
		t.Errorf("tcp check of the slot: %v", err)
	}
	cmd := &config.Health{Command: `test "$HERO_UPSTREAM" = 10.0.0.1:81`, Timeout: config.Duration(time.Second), StableFor: 1, Interval: config.Duration(time.Millisecond)}
	if err := slotHealthCheck(cmd, t.TempDir(), []string{"PATH=" + os.Getenv("PATH")}, "10.0.0.1:81").wait(context.Background()); err != nil {
		t.Errorf("command did not get HERO_UPSTREAM: %v", err)
	}
}
