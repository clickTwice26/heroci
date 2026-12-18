package store

import (
	"context"
	"errors"
	"testing"
)

func TestApprovals(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	runID, _ := db.CreateRun(ctx, NewRun{Repo: "o/r", Event: "push", Ref: "main", SHA: "abc"}, "test")

	a, err := db.RequestApproval(ctx, runID, "o/r", "production", "abc")
	if err != nil || a.State != ApprovalPending {
		t.Fatalf("request = %+v, %v", a, err)
	}
	if pending, _ := db.PendingApprovals(ctx); len(pending) != 1 {
		t.Errorf("pending = %d", len(pending))
	}

	decided, err := db.DecideApproval(ctx, a.ID, ApprovalApproved, "cli:alice", "looks good")
	if err != nil || decided.State != ApprovalApproved || decided.DecidedBy != "cli:alice" {
		t.Fatalf("decide = %+v, %v", decided, err)
	}
	if _, err := db.DecideApproval(ctx, a.ID, ApprovalRejected, "cli:bob", ""); !errors.Is(err, ErrConflict) {
		t.Errorf("second decision: err = %v, want ErrConflict", err)
	}
	if _, err := db.DecideApproval(ctx, 999, ApprovalRejected, "cli:bob", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown approval: err = %v, want ErrNotFound", err)
	}

	// A retried run asks again and finds the decision.
	again, err := db.RequestApproval(ctx, runID, "o/r", "production", "abc")
	if err != nil || again.ID != a.ID || again.State != ApprovalApproved {
		t.Errorf("request after decision = %+v, %v", again, err)
	}
	if list, _ := db.RunApprovals(ctx, runID); len(list) != 1 {
		t.Errorf("run approvals = %d", len(list))
	}
}
