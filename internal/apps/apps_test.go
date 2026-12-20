package apps

import (
	"bytes"
	"context"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNewAccess(t *testing.T) {
	for _, tt := range []struct {
		service, dir string
		ok           bool
	}{
		{"myapp", "/srv/myapp", true},
		{"myapp.service", "/var/www/myapp", true},
		{"my-app_2.web", "/opt/my.app", true},
		{"hero", "/srv/hero", false},
		{"web@1", "/srv/web", false},
		{"a;reboot", "/srv/a", false},
		{"myapp", "", false},
		{"myapp", "srv/myapp", false},
		{"myapp", "/srv", false},
		{"myapp", "/var/lib", false},
		{"myapp", "/etc/myapp", false},
		{"myapp", "/srv/../etc", false},
		{"myapp", "/srv/my app", false},
		{"myapp", "/srv/%h", false},
		{"myapp", "/srv/a\nExecStart=x", false},
	} {
		if _, err := NewAccess(tt.service, tt.dir); (err == nil) != tt.ok {
			t.Errorf("NewAccess(%q, %q) = %v, want ok=%v", tt.service, tt.dir, err, tt.ok)
		}
	}
}

// fakeServer is a System on a temporary folder whose systemd knows hero
// and myapp.
type fakeServer struct {
	System
	calls []string
	group string // who Own gave the folder to
}

func newFakeServer(t *testing.T, myapp string) *fakeServer {
	s := &fakeServer{}
	s.System = System{
		Root: t.TempDir(),
		Run: func(_ context.Context, argv ...string) (string, error) {
			s.calls = append(s.calls, strings.Join(argv, " "))
			switch argv[len(argv)-1] {
			case "hero.service", "other.service":
				return map[string]string{"hero.service": "LoadState=loaded\nUser=hero\n", "other.service": "LoadState=not-found\n"}[argv[len(argv)-1]], nil
			case "myapp.service":
				return "LoadState=loaded\n" + myapp, nil
			case "web":
				return "web-group\n", nil
			}
			return "", nil
		},
		Own:    func(_, group string) error { s.group = group; return nil },
		Printf: t.Logf,
	}
	return s
}

func TestAllow(t *testing.T) {
	ctx := context.Background()
	s := newFakeServer(t, "User=web\nGroup=\nDynamicUser=no\n")
	a := Access{Service: "myapp", Dir: "/srv/myapp"}
	if err := Allow(ctx, s.System, a, ""); err != nil {
		t.Fatal(err)
	}
	if s.group != "web-group" {
		t.Errorf("group = %q, want the primary group of the service's user", s.group)
	}
	if info, err := os.Stat(filepath.Join(s.Root, "srv/myapp")); err != nil || info.Mode().Perm() != 0o750 || info.Mode()&fs.ModeSetgid == 0 {
		t.Errorf("folder: %v, %v; want setgid and 0750", info.Mode(), err)
	}
	for name, want := range map[string]string{
		"hero.service.d/app-myapp.conf": "\nReadWritePaths=-/srv/myapp\n",
		"hero-restart-myapp.socket":     "\nSocketUser=hero\nSocketMode=0600\n",
		"hero-restart-myapp@.service":   "systemctl restart myapp.service && echo restarted",
	} {
		data, err := os.ReadFile(filepath.Join(s.Root, unitDir, name))
		if err != nil || !strings.Contains(string(data), want) {
			t.Errorf("%s lacks %q (%v):\n%s", name, want, err, data)
		}
	}
	const restartHero = "systemctl try-restart hero.service"
	if !slices.Contains(s.calls, restartHero) {
		t.Errorf("hero was not restarted to see the folder: %v", s.calls)
	}

	// Again, with a release there: nothing changed, so hero keeps running.
	s.calls = nil
	if err := os.MkdirAll(filepath.Join(s.Root, "srv/myapp/releases"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := Allow(ctx, s.System, a, "staff"); err != nil {
		t.Fatal(err)
	}
	if s.group != "staff" || slices.Contains(s.calls, restartHero) {
		t.Errorf("second time: group %q, calls %v", s.group, s.calls)
	}
}

func TestAllowRefuses(t *testing.T) {
	a := Access{Service: "myapp", Dir: "/srv/myapp"}
	inUse := func(t *testing.T, root string) {
		if err := os.MkdirAll(filepath.Join(root, "srv/myapp/photos"), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	link := func(t *testing.T, root string) {
		if err := os.MkdirAll(filepath.Join(root, "srv"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(t.TempDir(), filepath.Join(root, "srv/myapp")); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		name   string
		access Access
		unit   string
		setup  func(*testing.T, string)
		want   string
	}{
		{"unknown service", Access{Service: "other", Dir: "/srv/other"}, "", nil, "no systemd service other"},
		{"dynamic user", a, "User=x\nDynamicUser=yes\n", nil, "DynamicUser"},
		{"folder in use", a, "", inUse, "already holds other files"},
		{"symbolic link", a, "", link, "not a folder"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newFakeServer(t, tt.unit)
			if tt.setup != nil {
				tt.setup(t, s.Root)
			}
			if err := Allow(context.Background(), s.System, tt.access, ""); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
			if s.group != "" {
				t.Error("the folder was given away")
			}
		})
	}
}

// answering is a socket that says answer to whoever connects.
func answering(t *testing.T, answer string) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "apps") // short: socket paths are limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "s")
	l, err := net.Listen("unix", path)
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
			if answer == "" {
				continue // never answers, never closes
			}
			_, _ = conn.Write([]byte(answer))
			_ = conn.Close()
		}
	}()
	return path
}

func TestRestart(t *testing.T) {
	ctx := context.Background()
	var out bytes.Buffer
	if err := Restart(ctx, answering(t, "restarted\n"), "myapp", &out); err != nil || out.Len() != 0 {
		t.Errorf("restart: %v, printed %q", err, out.String())
	}
	err := Restart(ctx, answering(t, "Job for myapp.service failed.\n"), "myapp", &out)
	if err == nil || !strings.Contains(out.String(), "Job for myapp") {
		t.Errorf("failed restart: err %v, printed %q", err, out.String())
	}
	if err := Restart(ctx, filepath.Join(t.TempDir(), "none"), "myapp", &out); err == nil || !strings.Contains(err.Error(), "sudo hero app allow myapp") {
		t.Errorf("not allowed yet: %v", err)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := Restart(short, answering(t, ""), "myapp", &out); err == nil {
		t.Error("a restart that never ends did not stop with its context")
	}
}
