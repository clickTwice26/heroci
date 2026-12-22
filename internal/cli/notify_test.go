//go:build unix

package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
)

func TestNotify(t *testing.T) {
	var tested string
	target := fakeServer(t, withHello(func(_ context.Context, method string, params json.RawMessage, _ func(any) error) (any, error) {
		switch method {
		case "notify.list":
			return []server.NotifyChannel{{Name: "team", Type: "slack", ChannelStatus: store.ChannelStatus{Pending: 2, LastError: "403"}}}, nil
		case "notify.test":
			var p server.NotifyTestParams
			_ = json.Unmarshal(params, &p)
			tested = p.Channel
			return nil, nil
		}
		return nil, errcode.New(errcode.UnsupportedRequest, "no")
	}))
	env := map[string]string{"HERO_SERVER": target}

	if code, out, _ := remoteCLI(t, env, "notify"); code != ExitOK || !strings.Contains(out, "2 waiting, last error: 403") {
		t.Errorf("notify: exit %d, %q", code, out)
	}
	if code, out, _ := remoteCLI(t, env, "notify", "list", "--json"); code != ExitOK || !strings.Contains(out, `"pending": 2`) {
		t.Errorf("notify --json: exit %d, %q", code, out)
	}
	if code, out, _ := remoteCLI(t, env, "notify", "test", "team"); code != ExitOK || tested != "team" {
		t.Errorf("notify test: exit %d, %q, tested %q", code, out, tested)
	}
	if code, _, _ := remoteCLI(t, env, "notify", "test"); code != ExitUsage {
		t.Errorf("notify test without a channel: exit %d", code)
	}
}
