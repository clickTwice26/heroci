package apps

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// ProxyAccess is one upstream heroci may move the traffic of.
type ProxyAccess struct {
	Type string // nginx, haproxy or traefik
	Name string // the upstream, backend or service name
	File string // the file the helper writes
}

// ProxyFileHeader starts every file heroci writes for a proxy, so a file
// of the administrator's is never overwritten.
const ProxyFileHeader = "# Written by heroci."

var (
	upstreamName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	proxyFile    = regexp.MustCompile(`^(/[A-Za-z0-9_][A-Za-z0-9._-]*){2,}$`)
)

// proxyFiles is where each proxy's file goes by default.
var proxyFiles = map[string]func(name string) string{
	"nginx":   func(name string) string { return "/etc/nginx/conf.d/hero-" + name + ".conf" },
	"haproxy": func(name string) string { return "/etc/haproxy/hero-" + name + ".cfg" },
	"traefik": func(name string) string { return "/etc/traefik/dynamic/hero-" + name + ".yml" },
}

// NewProxyAccess checks what an administrator named. An empty file means
// the proxy's usual place.
func NewProxyAccess(proxyType, name, path string) (ProxyAccess, error) {
	usual, ok := proxyFiles[proxyType]
	if !ok {
		return ProxyAccess{}, errcode.New(errcode.Usage, "give --type nginx, haproxy or traefik (Caddy needs no permission: heroci uses its admin API)")
	}
	if !upstreamName.MatchString(name) {
		return ProxyAccess{}, errcode.New(errcode.Usage, "%q is not a name for an upstream; use letters, digits, '-' and '_'", name)
	}
	if path == "" {
		path = usual(name)
	}
	if !proxyFile.MatchString(path) || filepath.Ext(path) != filepath.Ext(usual(name)) {
		return ProxyAccess{}, errcode.New(errcode.Usage, "%q cannot be the file; use an absolute path ending in %s", path, filepath.Ext(usual(name)))
	}
	return ProxyAccess{Type: proxyType, Name: name, File: path}, nil
}

// ProxySocketPath is the socket that moves the traffic of an upstream.
func ProxySocketPath(proxyType, name string) string {
	return filepath.Join("/run/hero-proxies", proxyType+"-"+name+".sock")
}

func (a ProxyAccess) unit() string { return "hero-proxy-" + a.Type + "-" + a.Name }

// units are the socket heroci talks to, and the helper it starts.
func (a ProxyAccess) units() []file {
	written := "# Written by `hero proxy allow " + a.Name + "`.\n"
	return []file{
		{filepath.Join(unitDir, a.unit()+".socket"),
			written + socketUnit("Lets heroci move the traffic of "+a.Name, ProxySocketPath(a.Type, a.Name))},
		{filepath.Join(unitDir, a.unit()+"@.service"), written + `[Unit]
Description=Moves the traffic of ` + a.Name + ` for heroci
CollectMode=inactive-or-failed

[Service]
Type=oneshot
ExecStart=/usr/local/bin/hero proxy apply ` + a.Name + ` --type ` + a.Type + ` --file ` + a.File + `
StandardInput=socket
StandardOutput=socket
StandardError=journal
TimeoutStartSec=2min
`},
	}
}

// AllowProxy installs the helper for a, as root. It is safe to run again.
func AllowProxy(ctx context.Context, sys System, a ProxyAccess) error {
	if a.Type != "traefik" { // Traefik often runs in a container, and is never reloaded
		if _, err := sys.unit(ctx, a.Type); err != nil {
			return err
		}
	}
	if err := sys.checkProxyFile(a.File); err != nil {
		return err
	}
	for _, f := range a.units() {
		if _, err := sys.write(f); err != nil {
			return err
		}
	}
	if err := sys.listen(ctx, a.unit()+".socket"); err != nil {
		return err
	}
	sys.Printf("heroci may now move the traffic of %s, in %s", a.Name, a.File)
	return nil
}

// checkProxyFile wants a folder that exists, and a file that is heroci's
// or not there yet.
func (s System) checkProxyFile(path string) error {
	if info, err := os.Stat(filepath.Join(s.Root, filepath.Dir(path))); err != nil || !info.IsDir() {
		return errcode.New(errcode.AppAccess, "there is no folder %s; create it, or name another file with --file", filepath.Dir(path))
	}
	data, err := os.ReadFile(filepath.Join(s.Root, path)) //nolint:gosec // named by the administrator
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(data, []byte(ProxyFileHeader)) {
		return errcode.New(errcode.AppAccess, "%s exists and is not heroci's; name another file with --file", path)
	}
	return nil
}
