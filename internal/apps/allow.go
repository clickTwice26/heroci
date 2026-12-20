package apps

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// System is the server Allow changes. Tests use one of their own.
type System struct {
	Root string // prefix of every path; "" for the real server
	// Run runs a program and returns its output.
	Run func(ctx context.Context, argv ...string) (string, error)
	// Own gives a folder to the hero user and a group.
	Own func(dir, group string) error
	// Printf tells the administrator what was done.
	Printf func(format string, args ...any)
}

// Allow opens what a needs, as root. group is who may read the releases;
// empty means the group the service runs as. It is safe to run again.
func Allow(ctx context.Context, sys System, a Access, group string) error {
	if _, err := sys.unit(ctx, "hero"); err != nil {
		return err
	}
	app, err := sys.unit(ctx, a.Service)
	if err != nil {
		return err
	}
	if group == "" {
		if group, err = sys.groupOf(ctx, app); err != nil {
			return err
		}
	}
	if err := sys.prepareDir(a.Dir, group); err != nil {
		return err
	}

	sandboxChanged, err := sys.write(a.dropIn())
	if err != nil {
		return err
	}
	for _, f := range a.restartUnits() {
		if _, err := sys.write(f); err != nil {
			return err
		}
	}
	if err := sys.listen(ctx, a.socketUnit()); err != nil {
		return err
	}
	if sandboxChanged {
		sys.Printf("restarting heroci to use the folder; running jobs get time to finish")
		if _, err := sys.Run(ctx, "systemctl", "try-restart", "hero.service"); err != nil {
			return err
		}
	}
	sys.Printf("heroci may now write to %s and restart %s", a.Dir, a.Service)
	return nil
}

// listen starts a socket unit that was just written, now and at boot.
func (s System) listen(ctx context.Context, unit string) error {
	for _, argv := range [][]string{
		{"systemctl", "daemon-reload"},
		{"systemctl", "enable", "--quiet", unit},
		{"systemctl", "restart", unit},
	} {
		if _, err := s.Run(ctx, argv...); err != nil {
			return err
		}
	}
	return nil
}

// unit returns what systemd knows about a service.
func (s System) unit(ctx context.Context, service string) (map[string]string, error) {
	out, err := s.Run(ctx, "systemctl", "show", "--property=LoadState,User,Group,DynamicUser", service+".service")
	if err != nil {
		return nil, err
	}
	props := map[string]string{}
	for line := range strings.Lines(out) {
		k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
		props[k] = v
	}
	if props["LoadState"] != "loaded" {
		return nil, errcode.New(errcode.AppAccess, "this server has no systemd service %s; install it first", service)
	}
	return props, nil
}

// groupOf is the group a service's processes run as.
func (s System) groupOf(ctx context.Context, unit map[string]string) (string, error) {
	switch {
	case unit["DynamicUser"] == "yes":
		return "", errcode.New(errcode.AppAccess, "the service uses DynamicUser, so it has no lasting group; name one with --group and SupplementaryGroups=")
	case unit["Group"] != "":
		return unit["Group"], nil
	case unit["User"] == "":
		return "root", nil
	}
	out, err := s.Run(ctx, "id", "-gn", unit["User"])
	return strings.TrimSpace(out), err
}

// prepareDir makes dir heroci's. It refuses a folder in use for something
// else: its owner and mode would change under whoever uses it.
func (s System) prepareDir(dir, group string) error {
	path := filepath.Join(s.Root, dir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // parents such as /srv are public
		return err
	}
	if err := os.Mkdir(path, 0o750); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() { // a symbolic link too: what it names is not checked
		return errcode.New(errcode.AppAccess, "%s is not a folder", dir)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(path, "releases")); len(entries) > 0 && err != nil {
		return errcode.New(errcode.AppAccess, "%s already holds other files; use a new or empty folder", dir)
	}
	if err := s.Own(path, group); err != nil {
		return err
	}
	// Setgid: every release heroci makes in it gets the app's group, so the
	// app can read it and other users cannot.
	if err := os.Chmod(path, 0o750|fs.ModeSetgid); err != nil {
		return err
	}
	s.Printf("%s: written by hero, read by group %s", dir, group)
	return nil
}

// write writes f and reports whether that changed anything.
func (s System) write(f file) (bool, error) {
	path := filepath.Join(s.Root, f.path)
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, []byte(f.content)) { //nolint:gosec // a unit file of ours
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // systemd's folders are public
		return false, err
	}
	if err := os.WriteFile(path, []byte(f.content), 0o644); err != nil { //nolint:gosec // unit files are public
		return false, fmt.Errorf("write a unit file: %w", err)
	}
	s.Printf("wrote %s", f.path)
	return true, nil
}
