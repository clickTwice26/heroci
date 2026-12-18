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

func TestComposeProvider(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "docker")
	_ = os.WriteFile(bin, []byte(`#!/bin/sh
echo "$* | release=$HERO_RELEASE" >> `+log+"\n"), 0o700)

	state := filepath.Join(t.TempDir(), "acme%2Fapp", "prod")
	c := &config.Deploy{Provider: config.ProviderCompose, Compose: &config.Compose{Project: "shop", Files: []string{"deploy/compose.yaml"}}}
	p := newComposeProvider(c, shell{out: &bytes.Buffer{}}, state, 1)
	p.bin = bin

	src := t.TempDir()
	_ = os.MkdirAll(filepath.Join(src, "deploy"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "deploy/compose.yaml"), []byte("services: {web: {image: 'shop:${HERO_RELEASE}'}}"), 0o600)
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
	if _, err := os.Stat(filepath.Join(state, r1.ID, "deploy/compose.yaml")); err != nil {
		t.Errorf("compose file not kept: %v", err)
	}
	data, _ := os.ReadFile(log)
	calls := string(data)
	saved1 := filepath.Join(state, r1.ID)
	for _, want := range []string{
		"compose --project-name shop --project-directory " + src + " --file " + saved1 + "/deploy/compose.yaml build | release=00000001-a",
		"compose --project-name shop --project-directory " + saved1 + " --file " + saved1 + "/deploy/compose.yaml up --detach --remove-orphans | release=00000001-a",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("no call %q in:\n%s", want, calls)
		}
	}
	if strings.Count(calls, "up --detach --remove-orphans | release=00000001-a") != 2 {
		t.Errorf("rollback did not bring up release 1 again:\n%s", calls)
	}

	if err := p.Cleanup(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(saved1); !os.IsNotExist(err) {
		t.Errorf("old release kept after cleanup: %v", err)
	}
	if err := p.Rollback(ctx, r1); err == nil {
		t.Error("rollback to a removed release succeeded")
	}
}
