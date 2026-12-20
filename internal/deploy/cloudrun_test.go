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

func TestCloudRunProvider(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "gcloud")
	// A revision exists once deployed, and cannot be created twice.
	_ = os.WriteFile(bin, []byte(`#!/bin/sh
echo "$*" >> `+log+`
case "$*" in
  *"revisions describe"*) test -e "`+dir+`/rev-$4" ;;
  "run deploy"*) test ! -e "`+dir+`/rev-$3-$9" && touch "`+dir+`/rev-$3-$7" ;;
esac
`), 0o700)
	c := &config.Deploy{Provider: config.ProviderCloudRun, CloudRun: &config.CloudRun{
		Service: "web", Region: "europe-west4", Project: "shop", Image: "europe-docker.pkg.dev/shop/app/web:${HERO_SHA}"}}
	p := newCloudRunProvider(c, shell{env: os.Environ(), out: &bytes.Buffer{}})
	p.bin = bin

	r1 := Release{ID: "00000001-a", SHA: "aaa", Source: t.TempDir()}
	r2 := Release{ID: "00000002-b", SHA: "bbb", Source: r1.Source}
	for _, r := range []Release{r1, r1, r2} { // r1 twice: prepared again after a crash
		if _, err := p.Prepare(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Activate(ctx, r2); err != nil {
		t.Fatal(err)
	}
	if err := p.Rollback(ctx, r1); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(log)
	calls := string(data)
	flags := " --region europe-west4 --quiet --project shop\n"
	deploy1 := "run deploy web --image europe-docker.pkg.dev/shop/app/web:aaa --revision-suffix 00000001-a --no-traffic" + flags
	if strings.Count(calls, deploy1) != 1 {
		t.Errorf("want %q once in:\n%s", deploy1, calls)
	}
	live := "run services update-traffic web --to-revisions web-00000002-b=100" + flags
	back := "run services update-traffic web --to-revisions web-00000001-a=100" + flags
	if !strings.HasSuffix(calls, live+back) {
		t.Errorf("want the traffic on release 2, then back on 1:\n%s", calls)
	}
}
