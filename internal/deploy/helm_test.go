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

func TestHelmProvider(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "helm")
	// Each upgrade makes a new revision, as helm does.
	_ = os.WriteFile(bin, []byte(`#!/bin/sh
echo "$*" >> `+log+`
case "$*" in
  *"--dry-run"*) ;;
  *upgrade*) echo x >> `+dir+`/revs ;;
  *status*) printf '{"name":"web","version":%d}' "$(wc -l < `+dir+`/revs)" ;;
esac
`), 0o700)

	c := &config.Deploy{Provider: config.ProviderHelm, Helm: &config.Helm{Chart: "charts/web", Release: "web", Namespace: "shop",
		Values: []string{"deploy/prod.yaml"}, Set: map[string]string{"image.tag": "${HERO_RELEASE}", "hosts": "a,b"}}}
	p := newHelmProvider(c, shell{out: &bytes.Buffer{}}, filepath.Join(t.TempDir(), "state"), 2)
	p.bin = bin
	r1 := Release{ID: "00000001-a", SHA: "a", Source: t.TempDir()}
	r2 := Release{ID: "00000002-b", SHA: "b", Source: r1.Source}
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
	data, _ := os.ReadFile(log)
	calls := string(data)
	for _, want := range []string{
		"--namespace shop upgrade --install web charts/web --values deploy/prod.yaml --set-string hero.release=00000001-a --set-string hero.sha=a --set-string hosts=a\\,b --set-string image.tag=00000001-a --dry-run",
		"--wait --timeout 5m0s",
		"--namespace shop rollback web 1 --wait --timeout 5m0s",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("no call %q in:\n%s", want, calls)
		}
	}
	if err := p.Rollback(ctx, Release{ID: "00000000-never"}); err == nil {
		t.Error("rollback to a release helm never ran succeeded")
	}
}
