//go:build unix

package deploy

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
)

// fakeSSH is an ssh that runs the command here, with /srv/app moved to a
// folder per host, so several "hosts" share this machine.
func fakeSSH(t *testing.T, root string) string {
	t.Helper()
	bin := t.TempDir()
	script := `#!/bin/sh
while [ $# -gt 2 ]; do shift; done   # drop the options
host=$1; cmd=$(printf '%s' "$2" | sed "s#/srv/app#` + root + `/$host/srv/app#g")
echo "$host" >> ` + root + `/calls
exec sh -c "$cmd"
`
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin
}

func sshSetup(t *testing.T, check string, batch int) (*sshProvider, string, Release) {
	t.Helper()
	root := t.TempDir()
	bin := fakeSSH(t, root)
	src := t.TempDir()
	_ = os.MkdirAll(filepath.Join(src, "bin"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "bin", "app"), []byte("v1"), 0o600)
	c := &config.Deploy{Provider: config.ProviderSSH, Files: []string{"bin/app"}, To: "/srv/app",
		SSH: &config.SSH{Hosts: []string{"web1", "web2", "web3:2222"}, Batch: batch, Check: check}}
	sh := shell{env: []string{"PATH=" + bin + ":" + os.Getenv("PATH")}, out: &bytes.Buffer{}}
	p := newSSHProvider(c, sh, 2)
	p.bin = filepath.Join(bin, "ssh")
	p.checkTimeout = 3 * checkInterval / 2
	return p, root, Release{ID: "00000001-abc", SHA: "abc", Source: src}
}

func current(t *testing.T, root, host string) string {
	t.Helper()
	target, _ := os.Readlink(filepath.Join(root, host, "srv/app/current"))
	return filepath.Base(target)
}

func TestSSHDeploy(t *testing.T) {
	ctx := context.Background()
	p, root, r := sshSetup(t, "test -f bin/app", 1)
	if _, err := p.Prepare(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := p.Activate(ctx, r); err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"web1", "web2", "web3"} {
		if got := current(t, root, host); got != r.ID {
			t.Errorf("%s current = %q", host, got)
		}
		if data, _ := os.ReadFile(filepath.Join(root, host, "srv/app/current/bin/app")); string(data) != "v1" {
			t.Errorf("%s app = %q", host, data)
		}
	}

	// A second release, then back to the first.
	r2 := Release{ID: "00000002-def", SHA: "def", Source: r.Source}
	if _, err := p.Prepare(ctx, r2); err != nil {
		t.Fatal(err)
	}
	if err := p.Activate(ctx, r2); err != nil {
		t.Fatal(err)
	}
	if err := p.Rollback(ctx, r); err != nil {
		t.Fatal(err)
	}
	if got := current(t, root, "web2"); got != r.ID {
		t.Errorf("after rollback web2 current = %q", got)
	}

	// Cleanup keeps the newest `keep` releases and those asked for.
	for _, id := range []string{"00000003-a", "00000004-b"} {
		_ = os.MkdirAll(filepath.Join(root, "web1/srv/app/releases", id), 0o755)
	}
	if err := p.Cleanup(ctx, []string{r.ID}); err != nil {
		t.Fatal(err)
	}
	left, _ := os.ReadDir(filepath.Join(root, "web1/srv/app/releases"))
	var names []string
	for _, e := range left {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != "00000001-abc,00000003-a,00000004-b" {
		t.Errorf("releases left = %v", names)
	}
}

// A failing check stops the rolling deploy: later hosts keep the old
// release, and Rollback brings back the hosts already switched.
func TestSSHRollingStopsAtFailedCheck(t *testing.T) {
	ctx := context.Background()
	p, root, r := sshSetup(t, "test -f bin/app", 1)
	if _, err := p.Prepare(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := p.Activate(ctx, r); err != nil {
		t.Fatal(err)
	}

	r2 := Release{ID: "00000002-bad", SHA: "bad", Source: t.TempDir()}
	_ = os.MkdirAll(filepath.Join(r2.Source, "bin"), 0o755)
	_ = os.WriteFile(filepath.Join(r2.Source, "bin", "app"), []byte("v2"), 0o600)
	p.check = "grep -q v1 bin/app" // v2 fails its check
	if _, err := p.Prepare(ctx, r2); err != nil {
		t.Fatal(err)
	}
	if err := p.Activate(ctx, r2); err == nil || !strings.Contains(err.Error(), "web1") {
		t.Fatalf("Activate = %v, want web1's check to fail", err)
	}
	if got := current(t, root, "web2"); got != r.ID {
		t.Errorf("web2 was switched after web1 failed: %q", got)
	}
	if err := p.Rollback(ctx, r); err != nil {
		t.Fatal(err)
	}
	if got := current(t, root, "web1"); got != r.ID {
		t.Errorf("web1 after rollback = %q", got)
	}
}

func TestQuote(t *testing.T) {
	if got := quote("it's"); got != `'it'\''s'` {
		t.Errorf("quote = %s", got)
	}
}
