//go:build unix

package runner

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/pipeline"
)

func TestIDTokenReachesJobsThatAsk(t *testing.T) {
	f, err := config.Parse([]byte(`version: 1
jobs:
  deploy:
    id_token: true
    steps: [{run: 'test "$ACTIONS_ID_TOKEN_REQUEST_TOKEN" = tok-deploy'}]
  test:
    steps: [{run: 'test -z "$ACTIONS_ID_TOKEN_REQUEST_TOKEN"'}]
`))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := pipeline.Build(f, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	opts := testOptions(t, &out)
	var mu sync.Mutex
	granted, released := map[string]bool{}, map[string]bool{}
	opts.IDToken = func(job *pipeline.Job) (map[string]string, func()) {
		mu.Lock()
		defer mu.Unlock()
		granted[job.ID] = true
		return map[string]string{"ACTIONS_ID_TOKEN_REQUEST_TOKEN": "tok-" + job.ID}, func() {
			mu.Lock()
			defer mu.Unlock()
			released[job.ID] = true
		}
	}
	result := Run(context.Background(), plan, opts)
	if got := statuses(result); got["deploy"] != Success || got["test"] != Success {
		t.Fatalf("statuses = %v\n%s", got, out.String())
	}
	if !granted["deploy"] || !released["deploy"] || granted["test"] {
		t.Errorf("granted %v, released %v", granted, released)
	}

	out.Reset()
	opts.IDToken = nil
	result = Run(context.Background(), plan, opts)
	if got := statuses(result); got["deploy"] != Failed || !strings.Contains(out.String(), "no OIDC issuer here") {
		t.Errorf("without an issuer: %v\n%s", got, out.String())
	}
}
