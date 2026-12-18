package proxy

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
)

// Backend is one upstream and the share of traffic it gets.
type Backend struct {
	Name   string // slot name: blue or green
	Addr   string // host:port
	Weight int    // percent; backends with 0 are left out
}

// Router points the proxy at backends.
type Router interface {
	Route(ctx context.Context, backends []Backend) error
}

// Runner runs a shell command (check, reload) and returns its error.
type Runner func(ctx context.Context, command string) error

const defaultCaddyAdmin = "http://127.0.0.1:2019"

// New returns the Router for cfg.
func New(cfg *config.Proxy, run Runner) (Router, error) {
	switch cfg.Type {
	case config.ProxyCaddy:
		return &caddy{admin: cmp.Or(cfg.Admin, defaultCaddyAdmin), id: cfg.ID,
			client: &http.Client{Timeout: 10 * time.Second}}, nil
	case config.ProxyNginx:
		return &fileRouter{file: cfg.File, check: cfg.Check, reload: cfg.Reload, run: run, render: renderNginx(cfg.Name)}, nil
	case config.ProxyHAProxy:
		return &fileRouter{file: cfg.File, check: cfg.Check, reload: cfg.Reload, run: run, render: renderHAProxy(cfg.Name)}, nil
	case config.ProxyTraefik:
		return &fileRouter{file: cfg.File, render: renderTraefik(cfg.Name)}, nil
	}
	return nil, fmt.Errorf("unknown proxy %q", cfg.Type)
}

// live drops the backends that get no traffic.
func live(backends []Backend) []Backend {
	var out []Backend
	for _, b := range backends {
		if b.Weight > 0 {
			out = append(out, b)
		}
	}
	return out
}
