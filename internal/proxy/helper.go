package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"

	"github.com/clickTwice26/heroci/internal/apps"
	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/errcode"
)

// routed is the helper's last line when the proxy took the new backends.
const routed = "routed"

// maxRequest bounds what the helper reads: two backends are tiny.
const maxRequest = 4 << 10

// helperRouter has a helper running as root (hero proxy apply) write the
// file. hero serve's sandbox cannot, and must not: see package apps.
type helperRouter struct {
	socket, kind, name string
	out                io.Writer
}

func (h *helperRouter) Route(ctx context.Context, backends []Backend) error {
	request, err := json.Marshal(backends)
	if err != nil {
		return err
	}
	err = apps.Ask(ctx, h.socket, request, routed, h.out)
	if errors.Is(err, apps.ErrNotAllowed) {
		return errcode.New(errcode.AppAccess, "heroci may not move the traffic of %s yet; on the server, run: sudo hero proxy allow %s --type %s", h.name, h.name, h.kind)
	}
	if err != nil {
		return errcode.Wrap(errcode.AppAccess, err, "%s did not take the new upstream of %s, and keeps the old one", h.kind, h.name)
	}
	return nil
}

// commands test and load each proxy's file. They are fixed here, as root
// runs them: nothing in hero.yml reaches them.
func commands(a apps.ProxyAccess) (check, reload string) {
	switch a.Type {
	case config.ProxyNginx:
		return "nginx -t", "systemctl reload nginx"
	case config.ProxyHAProxy:
		return "haproxy -c -f /etc/haproxy/haproxy.cfg -f " + a.File, "systemctl reload haproxy"
	}
	return "", ""
}

// Apply is the helper: it reads backends from in, updates the proxy, and
// answers on out. It trusts nothing it reads.
func Apply(ctx context.Context, a apps.ProxyAccess, in io.Reader, out io.Writer) error {
	check, reload := commands(a)
	return apply(ctx, &config.Proxy{Type: a.Type, Name: a.Name, File: a.File, Check: check, Reload: reload}, in, out)
}

func apply(ctx context.Context, cfg *config.Proxy, in io.Reader, out io.Writer) error {
	backends, err := readBackends(in)
	if err != nil {
		_, _ = fmt.Fprintln(out, err)
		return err
	}
	unlock, err := lock(cfg.File)
	if err != nil {
		return err
	}
	defer unlock()

	// Kept until the end: if heroci is gone, writing to it must not stop
	// the helper between the new file and the reload.
	var log bytes.Buffer
	router, err := New(cfg, func(ctx context.Context, command string) error {
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
		cmd.Stdout, cmd.Stderr = &log, &log
		return cmd.Run()
	}, &log)
	if err != nil {
		return err
	}
	if err = router.Route(ctx, backends); err != nil {
		_, _ = fmt.Fprintf(out, "%s%v\n", log.String(), err)
		return err
	}
	_, _ = fmt.Fprintf(out, "%s%s\n", log.String(), routed)
	return nil
}

// lock lets one helper at a time change a file. The lock is on its folder,
// so no extra file is left in the proxy's configuration.
func lock(file string) (unlock func(), err error) {
	dir, err := os.Open(filepath.Dir(file))
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		_ = dir.Close()
		return nil, err
	}
	return func() { _ = dir.Close() }, nil
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,252}[A-Za-z0-9])?$`)

// readBackends accepts only what cannot be anything else than a backend
// once it is in a configuration file.
func readBackends(in io.Reader) ([]Backend, error) {
	var backends []Backend
	if err := json.NewDecoder(io.LimitReader(in, maxRequest)).Decode(&backends); err != nil {
		return nil, fmt.Errorf("read the backends: %w", err)
	}
	seen := map[string]bool{}
	for _, b := range backends {
		if (b.Name != "blue" && b.Name != "green") || seen[b.Name] {
			return nil, fmt.Errorf("backend %q: want blue and green, once each", b.Name)
		}
		seen[b.Name] = true
		if b.Weight < 0 || b.Weight > 100 {
			return nil, fmt.Errorf("backend %s: weight %d is not a percentage", b.Name, b.Weight)
		}
		if !isAddress(b.Addr) {
			return nil, fmt.Errorf("backend %s: %q is not host:port", b.Name, b.Addr)
		}
	}
	return backends, nil
}

func isAddress(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == "" // a zone may hold any character
	}
	return hostName.MatchString(host)
}
