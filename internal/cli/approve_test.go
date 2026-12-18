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

func TestApproveRejectAndList(t *testing.T) {
	var got []server.DecideParams
	target := fakeServer(t, withHello(func(_ context.Context, method string, params json.RawMessage, _ func(any) error) (any, error) {
		switch method {
		case "approvals.list":
			return []store.Approval{{RunID: 7, Repo: "acme/app", Env: "production", SHA: "abcdef123", State: "pending"}}, nil
		case "approvals.decide":
			var p server.DecideParams
			_ = json.Unmarshal(params, &p)
			got = append(got, p)
			state := store.ApprovalRejected
			if p.Approve {
				state = store.ApprovalApproved
			}
			return store.Approval{RunID: p.Run, Env: "production", State: state}, nil
		}
		return nil, errcode.New(errcode.UnsupportedRequest, "no")
	}))
	env := map[string]string{"HERO_SERVER": target}

	if code, out, _ := remoteCLI(t, env, "approvals"); code != ExitOK || !strings.Contains(out, "production") {
		t.Errorf("approvals: exit %d, %q", code, out)
	}
	if code, out, _ := remoteCLI(t, env, "approve", "7", "--reason", "ship it"); code != ExitOK || !strings.Contains(out, "approved") {
		t.Errorf("approve: exit %d, %q", code, out)
	}
	if code, out, _ := remoteCLI(t, env, "reject", "7", "--env", "production"); code != ExitOK || !strings.Contains(out, "rejected") {
		t.Errorf("reject: exit %d, %q", code, out)
	}
	if len(got) != 2 || !got[0].Approve || got[0].Reason != "ship it" || got[1].Approve || got[1].Env != "production" {
		t.Errorf("requests = %+v", got)
	}
}
