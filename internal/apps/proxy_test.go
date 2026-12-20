package apps

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewProxyAccess(t *testing.T) {
	for _, tt := range []struct {
		kind, name, file, want string // want "" means refused
	}{
		{"nginx", "web", "", "/etc/nginx/conf.d/hero-web.conf"},
		{"haproxy", "web", "", "/etc/haproxy/hero-web.cfg"},
		{"traefik", "web", "/opt/traefik/web.yml", "/opt/traefik/web.yml"},
		{"caddy", "web", "", ""},
		{"nginx", "web; include /etc/shadow", "", ""},
		{"nginx", "-web", "", ""},
		{"nginx", "web", "/etc/cron.d/web", ""},
		{"nginx", "web", "/etc/nginx/../cron.d/x.conf", ""},
		{"nginx", "web", "/etc/nginx/a b.conf", ""},
		{"nginx", "web", "web.conf", ""},
	} {
		a, err := NewProxyAccess(tt.kind, tt.name, tt.file)
		if a.File != tt.want || (err == nil) != (tt.want != "") {
			t.Errorf("NewProxyAccess(%q, %q, %q) = %+v, %v; want file %q", tt.kind, tt.name, tt.file, a, err, tt.want)
		}
	}
}

func TestAllowProxy(t *testing.T) {
	ctx := context.Background()
	s := newFakeServer(t, "")
	run := s.Run
	s.Run = func(ctx context.Context, argv ...string) (string, error) {
		if argv[len(argv)-1] == "nginx.service" {
			return "LoadState=loaded\n", nil
		}
		return run(ctx, argv...)
	}
	a := ProxyAccess{Type: "nginx", Name: "web", File: "/etc/nginx/conf.d/hero-web.conf"}
	if err := AllowProxy(ctx, s.System, a); err == nil || !strings.Contains(err.Error(), "no folder /etc/nginx/conf.d") {
		t.Errorf("without nginx's folder: %v", err)
	}
	file := filepath.Join(s.Root, a.File)
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("upstream web { server mine; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AllowProxy(ctx, s.System, a); err == nil || !strings.Contains(err.Error(), "not heroci's") {
		t.Errorf("over the administrator's file: %v", err)
	}
	_ = os.Remove(file)
	if err := AllowProxy(ctx, s.System, a); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"hero-proxy-nginx-web.socket":   "\nListenStream=" + ProxySocketPath("nginx", "web") + "\nSocketUser=hero\nSocketMode=0600\n",
		"hero-proxy-nginx-web@.service": "\nExecStart=/usr/local/bin/hero proxy apply web --type nginx --file /etc/nginx/conf.d/hero-web.conf\n",
	} {
		data, err := os.ReadFile(filepath.Join(s.Root, unitDir, name))
		if err != nil || !strings.Contains(string(data), want) {
			t.Errorf("%s lacks %q (%v):\n%s", name, want, err, data)
		}
	}
}
