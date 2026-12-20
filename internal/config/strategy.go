package config

import (
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Rollout strategies and the proxies that carry them out.
const (
	StrategyBlueGreen = "blue_green"
	StrategyCanary    = "canary"

	ProxyCaddy   = "caddy"
	ProxyNginx   = "nginx"
	ProxyHAProxy = "haproxy"
	ProxyTraefik = "traefik"
)

// UpstreamVar is replaced, in a health check, by the address of the slot
// being checked: the health check must reach the new release directly,
// not through the proxy.
const UpstreamVar = "${HERO_UPSTREAM}"

// slotProviders can run a release in a slot.
var slotProviders = []string{ProviderDocker, ProviderScript}

func (c *checker) checkStrategy(p []string, d *Deploy) {
	s := d.Strategy
	if s == nil {
		if d.Docker != nil && d.Docker.Port != 0 {
			c.add(errcode.ConfigInvalid, at(p, "docker", "port"), "is only used with a `strategy:`; publish ports with `ports:`")
		}
		return
	}
	sp := at(p, "strategy")
	if s.Type != StrategyBlueGreen && s.Type != StrategyCanary {
		c.add(errcode.ConfigInvalid, at(sp, "type"), "must be %s or %s", StrategyBlueGreen, StrategyCanary)
	}
	if !slices.Contains(slotProviders, d.Provider) {
		c.add(errcode.ConfigInvalid, sp, "the %s provider cannot run two releases side by side; strategies work with %s",
			d.Provider, strings.Join(slotProviders, " and "))
	}
	for key, addr := range map[string]string{"blue": s.Blue, "green": s.Green} {
		if _, port, err := net.SplitHostPort(addr); err != nil || port == "" {
			c.add(errcode.ConfigInvalid, at(sp, key), "needs the slot's host:port, e.g. 127.0.0.1:8081")
		}
	}
	if s.Blue != "" && s.Blue == s.Green {
		c.add(errcode.ConfigInvalid, sp, "blue and green must listen on different addresses")
	}
	last := 0
	for _, step := range s.Steps {
		if step <= last || step >= 100 {
			c.add(errcode.ConfigInvalid, at(sp, "steps"), "must rise from 1 to 99, e.g. [10, 50]; 100%% is the last step")
			break
		}
		last = step
	}
	if s.Type != StrategyCanary && (len(s.Steps) > 0 || s.StepTime != 0) {
		c.add(errcode.ConfigInvalid, sp, "steps and step_time are for the canary strategy")
	}
	if s.StepTime < 0 {
		c.add(errcode.ConfigInvalid, at(sp, "step_time"), "must be positive")
	}
	c.checkUpstreamHealth(p, d.Health)
	c.checkProxy(at(sp, "proxy"), s.Proxy)
	if d.Provider == ProviderDocker && d.Docker != nil {
		if d.Docker.Port <= 0 || d.Docker.Port > 65535 {
			c.add(errcode.ConfigInvalid, at(p, "docker", "port"), "with a strategy, set the port the app listens on in the container")
		}
		if len(d.Docker.Ports) > 0 {
			c.add(errcode.ConfigInvalid, at(p, "docker", "ports"), "with a strategy, heroci publishes each slot's address; leave ports out")
		}
	}
}

// checkUpstreamHealth makes sure the health check can reach a slot.
func (c *checker) checkUpstreamHealth(p []string, h *Health) {
	if h == nil || (h.Command == "" && !strings.Contains(h.URL+h.TCP, UpstreamVar)) {
		c.add(errcode.ConfigInvalid, at(p, "health"),
			"a strategy needs a health check of the new slot: url: http://%s/health, tcp: %s, or a command using $HERO_UPSTREAM",
			UpstreamVar, UpstreamVar)
	}
}

func (c *checker) checkProxy(p []string, x *Proxy) {
	if x == nil {
		c.add(errcode.ConfigInvalid, p, "a strategy needs `proxy:` with a type: caddy, nginx, haproxy or traefik")
		return
	}
	switch x.Type {
	case ProxyCaddy:
		if x.ID == "" {
			c.add(errcode.ConfigInvalid, at(p, "id"), "set the @id you gave your reverse_proxy handler in Caddy's config")
		}
		if u, err := url.Parse(x.Admin); x.Admin != "" && (err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "") {
			c.add(errcode.ConfigInvalid, at(p, "admin"), "%q is not the admin API's http:// address", x.Admin)
		}
	case ProxyNginx, ProxyHAProxy, ProxyTraefik:
		if x.File == "" { // the server's helper has the file and the commands
			if x.Check != "" || x.Reload != "" {
				c.add(errcode.ConfigInvalid, at(p, "file"), "check and reload need `file:`; leave all three out after `sudo hero proxy allow` on the server")
			}
		} else if !filepath.IsAbs(x.File) {
			c.add(errcode.ConfigInvalid, at(p, "file"), "must be the absolute path of the file heroci writes for %s", x.Type)
		}
		if !namePattern.MatchString(x.Name) {
			c.add(errcode.ConfigInvalid, at(p, "name"), "set the name your %s config uses for it (letters, digits, '-', '_')", x.Type)
		}
		if x.Type != ProxyTraefik && x.File != "" && x.Reload == "" {
			c.add(errcode.ConfigInvalid, at(p, "reload"), "set the command that loads %s's new config", x.Type)
		}
	default:
		c.add(errcode.ConfigInvalid, at(p, "type"), "must be caddy, nginx, haproxy or traefik")
	}
}
