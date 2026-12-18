package server

import (
	"context"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/store"
)

func TestAPIApprovals(t *testing.T) {
	e := newAPIEnv(t)
	ctx := context.Background()
	id := e.queue(t, "acme/app")

	wantCode(t, e.call(t, "approvals.decide", DecideParams{Run: id, Approve: true}, nil), errcode.ApprovalNotFound)

	for _, env := range []string{"production", "staging"} {
		if _, err := e.db.RequestApproval(ctx, id, "acme/app", env, "abc123"); err != nil {
			t.Fatal(err)
		}
	}
	var pending []store.Approval
	if err := e.call(t, "approvals.list", ApprovalsParams{}, &pending); err != nil || len(pending) != 2 {
		t.Fatalf("pending = %v, %v", pending, err)
	}

	wantCode(t, e.call(t, "approvals.decide", DecideParams{Run: id, Approve: true}, nil), errcode.ApprovalNotFound) // which one?

	var got store.Approval
	if err := e.call(t, "approvals.decide", DecideParams{Run: id, Env: "production", Approve: true, Reason: "ship it"}, &got); err != nil {
		t.Fatal(err)
	}
	if got.State != store.ApprovalApproved || got.Reason != "ship it" || got.DecidedBy == "" {
		t.Errorf("decided = %+v", got)
	}
	wantCode(t, e.call(t, "approvals.decide", DecideParams{Run: id, Env: "production", Approve: false}, nil), errcode.ApprovalDecided)

	if err := e.call(t, "approvals.decide", DecideParams{Run: id, Approve: false, Reason: "not today"}, &got); err != nil || got.State != store.ApprovalRejected {
		t.Errorf("reject the only pending one: %+v, %v", got, err)
	}

	var detail RunDetail
	if err := e.call(t, "runs.get", RunID{ID: id}, &detail); err != nil || len(detail.Approvals) != 2 {
		t.Errorf("run detail approvals = %v, %v", detail.Approvals, err)
	}
}
