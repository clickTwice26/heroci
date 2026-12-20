package proxy

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/clickTwice26/heroci/internal/apps"
)

const header = apps.ProxyFileHeader + " Do not edit: every deploy rewrites this file.\n"

// fileRouter writes a config file the proxy reads, then checks and
// reloads the proxy. If the check or the reload fails, the old file is
// put back, so the proxy keeps working with what it had.
type fileRouter struct {
	file   string
	check  string // optional
	reload string // optional (Traefik watches the file)
	run    Runner
	render func([]Backend) string
}

func (f *fileRouter) Route(ctx context.Context, backends []Backend) error {
	backends = live(backends)
	if len(backends) == 0 {
		return errors.New("no backend gets traffic")
	}
	old, err := os.ReadFile(f.file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	hadFile := err == nil
	if err := writeAtomic(f.file, []byte(f.render(backends))); err != nil {
		return err
	}
	for _, command := range []string{f.check, f.reload} {
		if command == "" {
			continue
		}
		if err := f.run(ctx, command); err != nil {
			return errors.Join(fmt.Errorf("%s: %w", command, err), f.restore(old, hadFile))
		}
	}
	return nil
}

// restore puts the old file back. It does not reload: the failed reload
// never loaded the new one.
func (f *fileRouter) restore(old []byte, hadFile bool) error {
	if !hadFile {
		return os.Remove(f.file)
	}
	return writeAtomic(f.file, old)
}

// writeAtomic replaces file in one rename, so the proxy never reads half
// of it.
func writeAtomic(file string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(file), "."+filepath.Base(file)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil { // the proxy runs as another user
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

func renderNginx(name string) func([]Backend) string {
	return func(backends []Backend) string {
		var b strings.Builder
		fmt.Fprintf(&b, "%supstream %s {\n", header, name)
		for _, be := range backends {
			fmt.Fprintf(&b, "    server %s weight=%d; # %s\n", be.Addr, be.Weight, be.Name)
		}
		b.WriteString("}\n")
		return b.String()
	}
}

func renderHAProxy(name string) func([]Backend) string {
	return func(backends []Backend) string {
		var b strings.Builder
		fmt.Fprintf(&b, "%sbackend %s\n    balance roundrobin\n", header, name)
		for _, be := range backends {
			fmt.Fprintf(&b, "    server %s %s weight %d check\n", be.Name, be.Addr, be.Weight)
		}
		return b.String()
	}
}

// renderTraefik writes a dynamic configuration file: a weighted service
// named name, made of one service per slot. Routers use name@file.
func renderTraefik(name string) func([]Backend) string {
	return func(backends []Backend) string {
		var b strings.Builder
		fmt.Fprintf(&b, "%shttp:\n  services:\n    %s:\n      weighted:\n        services:\n", header, name)
		for _, be := range backends {
			fmt.Fprintf(&b, "          - name: %s-%s\n            weight: %d\n", name, be.Name, be.Weight)
		}
		for _, be := range backends {
			fmt.Fprintf(&b, "    %s-%s:\n      loadBalancer:\n        servers:\n          - url: http://%s\n", name, be.Name, be.Addr)
		}
		return b.String()
	}
}
