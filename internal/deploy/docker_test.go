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

// fakeDocker logs its arguments, and lists three release tags.
func fakeDocker(t *testing.T) (bin, log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "calls")
	script := `#!/bin/sh
echo "$* | TOKEN=$TOKEN" >> ` + log + `
[ "$1" = images ] && printf '00000001-a\n00000003-c\n<none>\n00000002-b\n'
[ "$1" = rm ] && exit 1   # no container yet
exit 0
`
	bin = filepath.Join(dir, "docker")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, log
}

func TestDockerProvider(t *testing.T) {
	ctx := context.Background()
	bin, log := fakeDocker(t)
	c := &config.Deploy{Provider: config.ProviderDocker, Secrets: []string{"TOKEN"}, Docker: &config.Docker{
		Name: "web", Ports: []string{"127.0.0.1:8080:8080"}, Env: map[string]string{"MODE": "prod"}, Volumes: []string{"/srv/data:/data"},
	}}
	p := newDockerProvider(c, shell{env: []string{"TOKEN=s3cret"}, out: &bytes.Buffer{}}, 1)
	p.bin = bin
	r := Release{ID: "00000004-d", SHA: "d", Source: t.TempDir()}

	if _, err := p.Prepare(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := p.Activate(ctx, r); err != nil {
		t.Fatalf("Activate (no container yet): %v", err)
	}
	if err := p.Cleanup(ctx, []string{"00000001-a"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(log)
	calls := string(data)
	for _, want := range []string{
		"build --label dev.heroci.release=00000004-d --tag hero/web:00000004-d --file Dockerfile .",
		"rm --force web",
		"run --detach --name web --restart unless-stopped --label dev.heroci.release=00000004-d --publish 127.0.0.1:8080:8080 --volume /srv/data:/data --env MODE=prod --env TOKEN hero/web:00000004-d",
		"rmi hero/web:00000002-b", // newest (keep 1) and the asked-for one stay
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("no call %q in:\n%s", want, calls)
		}
	}
	for _, kept := range []string{"rmi hero/web:00000003-c", "rmi hero/web:00000001-a"} {
		if strings.Contains(calls, kept) {
			t.Errorf("removed a kept image: %s", kept)
		}
	}
	for _, line := range strings.Split(calls, "\n") {
		if args, _, _ := strings.Cut(line, " | "); strings.Contains(args, "s3cret") {
			t.Errorf("secret on the command line: %s", line)
		}
	}
}

func TestDockerStartSlot(t *testing.T) {
	bin, log := fakeDocker(t)
	c := &config.Deploy{Provider: config.ProviderDocker, Docker: &config.Docker{Name: "web", Port: 8080}}
	p := newDockerProvider(c, shell{out: &bytes.Buffer{}}, 1)
	p.bin = bin
	if err := p.StartSlot(context.Background(), Release{ID: "00000002-b"}, slot{"green", "127.0.0.1:8082"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(log)
	for _, want := range []string{"rm --force web-green", "run --detach --name web-green --restart unless-stopped --label dev.heroci.release=00000002-b --publish 127.0.0.1:8082:8080 hero/web:00000002-b"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("no call %q in:\n%s", want, data)
		}
	}
}
