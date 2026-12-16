//go:build unix

package deploy

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
)

func TestScriptProvider(t *testing.T) {
	ctx := context.Background()
	var log bytes.Buffer
	p := &scriptProvider{
		script: config.Script{
			Prepare:  `echo "prepare $HERO_RELEASE in $(basename "$PWD")"`,
			Activate: `echo "activate $HERO_SHA"`,
			Rollback: `echo "rollback to $HERO_RELEASE"`,
		},
		sh: shell{env: []string{"PATH=" + os.Getenv("PATH")}, out: &log},
	}
	src := t.TempDir()
	r := Release{ID: "00000002-b", SHA: "bbbbbbb", Source: src}
	dir, err := p.Prepare(ctx, r)
	if err != nil || dir != src {
		t.Fatalf("Prepare = %q, %v", dir, err)
	}
	if err := p.Activate(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := p.Rollback(ctx, Release{ID: "00000001-a", SHA: "aaaaaaa"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"prepare 00000002-b in ", "activate bbbbbbb", "rollback to 00000001-a"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, log.String())
		}
	}

	p.script.Activate = "exit 4"
	if err := p.Activate(ctx, r); err == nil {
		t.Error("a failing activate script did not fail")
	}
}
