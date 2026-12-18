package deploy

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/runner"
)

// Health check defaults, used when hero.yml leaves them out.
const (
	defaultHealthTimeout = 60 * time.Second
	defaultStableFor     = 10 * time.Second
	defaultInterval      = time.Second
	probeTimeout         = 5 * time.Second // one single check
)

// probe checks health once.
type probe func(ctx context.Context) error

// healthCheck is a configured health check, ready to run.
type healthCheck struct {
	probe     probe
	timeout   time.Duration // to become healthy
	stableFor time.Duration // to then stay healthy
	interval  time.Duration
}

func newHealthCheck(h *config.Health, dir string, env []string) healthCheck {
	c := healthCheck{
		timeout:   orDefault(h.Timeout, defaultHealthTimeout),
		stableFor: orDefault(h.StableFor, defaultStableFor),
		interval:  orDefault(h.Interval, defaultInterval),
	}
	switch {
	case h.URL != "":
		c.probe = httpProbe(h.URL)
	case h.TCP != "":
		c.probe = tcpProbe(h.TCP)
	default:
		c.probe = commandProbe(h.Command, dir, env)
	}
	return c
}

// slotHealthCheck is the health check aimed at one slot: ${HERO_UPSTREAM}
// in url and tcp becomes its address, and commands get HERO_UPSTREAM.
func slotHealthCheck(h *config.Health, dir string, env []string, upstream string) healthCheck {
	aimed := *h
	aimed.URL = strings.ReplaceAll(h.URL, config.UpstreamVar, upstream)
	aimed.TCP = strings.ReplaceAll(h.TCP, config.UpstreamVar, upstream)
	return newHealthCheck(&aimed, dir, append(append([]string(nil), env...), "HERO_UPSTREAM="+upstream))
}

func orDefault(d config.Duration, def time.Duration) time.Duration {
	if d > 0 {
		return time.Duration(d)
	}
	return def
}

// wait returns nil once the probe passed and then kept passing for
// stableFor. A failure during the stable period means the release is not
// healthy (it may be crash-looping), and is returned at once.
func (c healthCheck) wait(ctx context.Context) error {
	deadline := time.Now().Add(c.timeout)
	var lastErr error
	for {
		if lastErr = c.probe(ctx); lastErr == nil {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("not healthy after %s: %w", c.timeout, lastErr)
		}
		if err := sleep(ctx, c.interval); err != nil {
			return err
		}
	}

	stableUntil := time.Now().Add(c.stableFor)
	for time.Now().Before(stableUntil) {
		if err := sleep(ctx, c.interval); err != nil {
			return err
		}
		if err := c.probe(ctx); err != nil {
			return fmt.Errorf("became unhealthy within %s: %w", c.stableFor, err)
		}
	}
	return nil
}

// watch probes for d and fails at the first failure: a canary must stay
// healthy for the whole step, not just become healthy.
func (c healthCheck) watch(ctx context.Context, d time.Duration) error {
	until := time.Now().Add(d)
	for {
		if err := c.probe(ctx); err != nil {
			return fmt.Errorf("became unhealthy: %w", err)
		}
		if !time.Now().Before(until) {
			return nil
		}
		if err := sleep(ctx, min(c.interval, time.Until(until))); err != nil {
			return err
		}
	}
}

func httpProbe(url string) probe {
	client := &http.Client{
		Timeout: probeTimeout,
		// A redirect is an answer; following it could leave the service.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(ctx context.Context) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return fmt.Errorf("GET %s answered %s", url, resp.Status)
		}
		return nil
	}
}

func tcpProbe(addr string) probe {
	return func(ctx context.Context) error {
		d := net.Dialer{Timeout: probeTimeout}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return err
		}
		return conn.Close()
	}
}

func commandProbe(script, dir string, env []string) probe {
	return func(ctx context.Context) error {
		return runner.Exec(ctx, runner.Command{Script: script, Dir: dir, Env: env, Timeout: probeTimeout, Output: discard{}})
	}
}

// discard drops health check output: it would repeat every second.
type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
