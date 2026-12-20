package proxy

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
)

func TestReadBackendsRefuses(t *testing.T) {
	for _, in := range []string{
		``, `{}`, `[{"name":"red","addr":"a:1","weight":1}]`,
		`[{"name":"blue","addr":"a:1","weight":1},{"name":"blue","addr":"a:2","weight":1}]`,
		`[{"name":"blue","addr":"a:1","weight":101}]`,
		`[{"name":"blue","addr":"a:1; } server { root /","weight":1}]`,
		`[{"name":"blue","addr":"a\nb:1","weight":1}]`,
		`[{"name":"blue","addr":"unix:/var/run/docker.sock","weight":1}]`,
		`[{"name":"blue","addr":"[fe80::1%;}]:80","weight":1}]`,
		`[{"name":"blue","addr":"a:http","weight":1}]`,
		`[{"name":"blue","addr":"a:0","weight":1}]`,
	} {
		if got, err := readBackends(strings.NewReader(in)); err == nil {
			t.Errorf("%s: accepted as %+v", in, got)
		}
	}
	for _, addr := range []string{"127.0.0.1:8081", "web-1.internal:80", "[::1]:8081"} {
		if !isAddress(addr) {
			t.Errorf("%s refused", addr)
		}
	}
}

func FuzzIsAddress(f *testing.F) {
	f.Add("127.0.0.1:80")
	f.Add("[::1%eth0]:80")
	f.Add("a;b:80")
	f.Fuzz(func(t *testing.T, addr string) {
		if isAddress(addr) && strings.ContainsAny(addr, " \t\r\n;{}#\"'\\$%/") {
			t.Errorf("%q accepted", addr)
		}
	})
}

// helper serves apply on a socket, as systemd does with hero proxy apply.
func helper(t *testing.T, cfg *config.Proxy) (socket string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "px") // short: socket paths are limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			_ = apply(context.Background(), cfg, conn, conn)
			_ = conn.Close()
		}
	}()
	return l.Addr().String()
}

func TestHelper(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad")
	cfg := &config.Proxy{Type: config.ProxyNginx, Name: "web", File: filepath.Join(dir, "hero-web.conf"),
		Check: "if test -e " + bad + "; then echo emerg: no; exit 1; fi", Reload: "echo reloaded"}
	var out bytes.Buffer
	r := &helperRouter{socket: helper(t, cfg), kind: "nginx", name: "web", out: &out}

	if err := r.Route(ctx, canary[:1]); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(cfg.File)
	if !strings.Contains(string(before), "server 127.0.0.1:8081 weight=90;") || out.String() != "reloaded\n" {
		t.Errorf("file:\n%s\nprinted %q", before, out.String())
	}

	if err := os.WriteFile(bad, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.Route(ctx, canary); err == nil || !strings.Contains(out.String(), "emerg: no") {
		t.Errorf("refused by nginx: err %v, printed %q", err, out.String())
	}
	if after, _ := os.ReadFile(cfg.File); !bytes.Equal(after, before) {
		t.Errorf("the old file is not back:\n%s", after)
	}

	missing, err := New(&config.Proxy{Type: config.ProxyNginx, Name: "no-such"}, nil, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := missing.Route(ctx, canary); err == nil || !strings.Contains(err.Error(), "sudo hero proxy allow no-such --type nginx") {
		t.Errorf("not allowed: %v", err)
	}
}
