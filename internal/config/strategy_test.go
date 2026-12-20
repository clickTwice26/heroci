package config

import (
	"strings"
	"testing"
)

func TestStrategyRules(t *testing.T) {
	base := "version: 1\njobs:\n  a:\n    steps: [{run: x}]\ndeploy:\n  prod:\n"
	docker := "    provider: docker\n    docker: {name: web, port: 8080}\n    health: {url: 'http://${HERO_UPSTREAM}/health'}\n"
	valid := []string{
		docker + "    strategy: {type: blue_green, blue: '127.0.0.1:8081', green: '127.0.0.1:8082', proxy: {type: caddy, id: web}}\n",
		docker + "    strategy: {type: canary, blue: '127.0.0.1:8081', green: '127.0.0.1:8082', steps: [5, 25, 50], step_time: 30s,\n" +
			"      proxy: {type: nginx, file: /etc/nginx/conf.d/hero-web.conf, name: web, check: nginx -t, reload: nginx -s reload}}\n",
		"    provider: script\n    script: {activate: ./start.sh, rollback: ./start.sh}\n    health: {command: curl -f http://$HERO_UPSTREAM/}\n" +
			"    strategy: {type: blue_green, blue: '127.0.0.1:8081', green: '127.0.0.1:8082', proxy: {type: traefik, file: /etc/traefik/dyn/web.yml, name: web}}\n",
		docker + "    strategy: {type: blue_green, blue: '127.0.0.1:8081', green: '127.0.0.1:8082', proxy: {type: nginx, name: web}}\n",
	}
	for _, y := range valid {
		if _, err := Parse([]byte(base + y)); err != nil {
			t.Errorf("valid strategy refused: %v\n%s", err, y)
		}
	}

	slots := "blue: '127.0.0.1:8081', green: '127.0.0.1:8082'"
	for _, tt := range []struct{ yaml, want string }{
		{docker + "    strategy: {type: dark_launch, " + slots + ", proxy: {type: caddy, id: web}}\n", "must be blue_green or canary"},
		{docker + "    strategy: {type: blue_green, blue: '127.0.0.1:8081', green: '127.0.0.1:8081', proxy: {type: caddy, id: web}}\n", "different addresses"},
		{docker + "    strategy: {type: blue_green, blue: localhost, green: '127.0.0.1:8082', proxy: {type: caddy, id: web}}\n", "host:port"},
		{docker + "    strategy: {type: canary, " + slots + ", steps: [50, 10], proxy: {type: caddy, id: web}}\n", "must rise"},
		{docker + "    strategy: {type: blue_green, " + slots + ", steps: [10], proxy: {type: caddy, id: web}}\n", "for the canary strategy"},
		{docker + "    strategy: {type: blue_green, " + slots + "}\n", "needs `proxy:`"},
		{docker + "    strategy: {type: blue_green, " + slots + ", proxy: {type: caddy}}\n", "@id"},
		{docker + "    strategy: {type: blue_green, " + slots + ", proxy: {type: nginx, file: rel.conf, name: web}}\n", "absolute path"},
		{docker + "    strategy: {type: blue_green, " + slots + ", proxy: {type: haproxy, file: /etc/h.cfg, name: web}}\n", "loads haproxy"},
		{docker + "    strategy: {type: blue_green, " + slots + ", proxy: {type: nginx, name: web, reload: nginx -s reload}}\n", "need `file:`"},
		{"    provider: docker\n    docker: {name: web}\n    health: {url: 'http://127.0.0.1/health'}\n    strategy: {type: blue_green, " + slots + ", proxy: {type: caddy, id: web}}\n", "health check of the new slot"},
		{"    provider: docker\n    docker: {name: web}\n    health: {url: 'http://${HERO_UPSTREAM}/'}\n    strategy: {type: blue_green, " + slots + ", proxy: {type: caddy, id: web}}\n", "the port the app listens on"},
		{"    provider: release\n    files: [a]\n    to: /srv/a\n    health: {url: 'http://${HERO_UPSTREAM}/'}\n    strategy: {type: blue_green, " + slots + ", proxy: {type: caddy, id: web}}\n", "cannot run two releases"},
		{"    provider: docker\n    docker: {name: web, port: 80}\n", "only used with a `strategy:`"},
	} {
		_, err := Parse([]byte(base + tt.yaml))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("error %v, want %q for:\n%s", err, tt.want, tt.yaml)
		}
	}
}
