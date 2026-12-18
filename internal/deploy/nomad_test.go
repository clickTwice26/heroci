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

func TestNomadProvider(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "nomad")
	_ = os.WriteFile(bin, []byte("#!/bin/sh\necho \"$*\" >> "+log+"\n"), 0o700)

	src := t.TempDir()
	_ = os.MkdirAll(filepath.Join(src, "deploy"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "deploy/web.nomad.hcl"),
		[]byte(`job "web" { meta { release = "${HERO_RELEASE}" alloc = "${NOMAD_ALLOC_ID}" } }`), 0o600)
	c := &config.Deploy{Provider: config.ProviderNomad, Nomad: &config.Nomad{Job: "deploy/web.nomad.hcl", Namespace: "shop"}}
	p := newNomadProvider(c, shell{out: &bytes.Buffer{}}, filepath.Join(t.TempDir(), "state"), 2)
	p.bin = bin

	r1 := Release{ID: "00000001-a", SHA: "a", Source: src}
	r2 := Release{ID: "00000002-b", SHA: "b", Source: src}
	for _, r := range []Release{r1, r2} {
		if _, err := p.Prepare(ctx, r); err != nil {
			t.Fatal(err)
		}
		if err := p.Activate(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Rollback(ctx, r1); err != nil {
		t.Fatal(err)
	}
	saved1 := filepath.Join(p.state, r1.ID, "job.hcl")
	job, _ := os.ReadFile(saved1)
	if !strings.Contains(string(job), `release = "00000001-a"`) || !strings.Contains(string(job), "${NOMAD_ALLOC_ID}") {
		t.Errorf("saved job:\n%s", job)
	}
	data, _ := os.ReadFile(log)
	calls := string(data)
	if !strings.Contains(calls, "job validate -namespace shop "+saved1) {
		t.Errorf("no validate in:\n%s", calls)
	}
	if strings.Count(calls, "job run -namespace shop "+saved1) != 2 {
		t.Errorf("rollback did not run release 1's job again:\n%s", calls)
	}
}
