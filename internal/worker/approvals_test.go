//go:build unix

package worker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/deploy"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

func approvalPipeline(srv, timeout string) string {
	return withDeploy(srv, "true", "test -f dist/app") + "    approval: required\n    approval_timeout: " + timeout + "\n"
}

// decideWhenAsked waits for the run's approval to appear, then decides it.
func decideWhenAsked(t *testing.T, db *store.DB, runID int64, to string) {
	t.Helper()
	go func() {
		for range 500 {
			if list, _ := db.RunApprovals(context.Background(), runID); len(list) == 1 {
				_, _ = db.DecideApproval(context.Background(), list[0].ID, to, "cli:alice", "checked")
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
}

func TestDeployWaitsForApproval(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		decision string
		want     state.Run
		deployed bool
	}{
		{store.ApprovalApproved, state.Success, true},
		{store.ApprovalRejected, state.Failed, false},
	} {
		e := newEnv(t)
		e.deps.Deployer = &deploy.Engine{DB: e.deps.DB, Env: SafeEnv()}
		e.deps.ApprovalPoll = 10 * time.Millisecond
		srv := filepath.Join(t.TempDir(), "srv")
		run := e.queue("acme/app", e.commit(approvalPipeline(srv, "1h")))

		decideWhenAsked(t, e.deps.DB, run.ID, tt.decision)
		got := e.deps.execute(ctx, run)
		if got.state != tt.want {
			t.Errorf("%s: outcome = %+v, want %s", tt.decision, got, tt.want)
		}
		_, err := os.Stat(filepath.Join(srv, "current"))
		if (err == nil) != tt.deployed {
			t.Errorf("%s: deployed = %v, want %v", tt.decision, err == nil, tt.deployed)
		}
		if tt.decision == store.ApprovalRejected && !strings.Contains(got.reason, "rejected by cli:alice: checked") {
			t.Errorf("reason = %q", got.reason)
		}
	}
}

func TestApprovalExpires(t *testing.T) {
	e := newEnv(t)
	e.deps.Deployer = &deploy.Engine{DB: e.deps.DB, Env: SafeEnv()}
	e.deps.ApprovalPoll = 10 * time.Millisecond
	run := e.queue("acme/app", e.commit(approvalPipeline(filepath.Join(t.TempDir(), "srv"), "100ms")))

	got := e.deps.execute(context.Background(), run)
	if got.state != state.Failed || !strings.Contains(got.reason, "expired by hero") {
		t.Errorf("outcome = %+v", got)
	}
}

// heroci stopping leaves the approval pending; the retried run finds the
// decision a person made in between.
func TestApprovalSurvivesInterruption(t *testing.T) {
	e := newEnv(t)
	e.deps.Deployer = &deploy.Engine{DB: e.deps.DB, Env: SafeEnv()}
	e.deps.ApprovalPoll = 10 * time.Millisecond
	srv := filepath.Join(t.TempDir(), "srv")
	run := e.queue("acme/app", e.commit(approvalPipeline(srv, "1h")))

	ctx, stop := context.WithCancel(context.Background())
	time.AfterFunc(time.Second, stop)
	if got := e.deps.execute(ctx, run); got.state != state.Interrupted {
		t.Fatalf("outcome = %+v, want interrupted", got)
	}
	list, _ := e.deps.DB.RunApprovals(context.Background(), run.ID)
	if len(list) != 1 || list[0].State != store.ApprovalPending {
		t.Fatalf("approvals after interruption = %+v", list)
	}
	if _, err := e.deps.DB.DecideApproval(context.Background(), list[0].ID, store.ApprovalApproved, "cli:alice", ""); err != nil {
		t.Fatal(err)
	}
	if got := e.deps.execute(context.Background(), run); got.state != state.Success {
		t.Errorf("retry: outcome = %+v", got)
	}
}
