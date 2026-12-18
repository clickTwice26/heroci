package worker

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

// DefaultApprovalTimeout is how long a deploy waits for `hero approve`
// when hero.yml's approval_timeout is not set.
const DefaultApprovalTimeout = 24 * time.Hour

// approvalPoll is how often a waiting run looks for a decision.
const approvalPoll = time.Second

// waitForApproval blocks until a person approves or rejects the deploy of
// run to env, or the wait times out. A nil outcome means approved.
//
// The decision is in the database, one per run and environment. If heroci
// stops while a run waits, the approval stays pending and the retried run
// waits on the same one; a decision made meanwhile still counts.
func (d Deps) waitForApproval(ctx context.Context, run store.Run, env string, settings *config.Deploy, log *runner.Log) *outcome {
	prefix := "deploy:" + env
	a, err := d.DB.RequestApproval(ctx, run.ID, run.Repo, env, run.SHA)
	if err != nil {
		out := failure(ctx, fmt.Errorf("deploy to %s: ask for approval: %w", env, err))
		return &out
	}
	timeout := time.Duration(settings.ApprovalTimeout)
	if timeout == 0 {
		timeout = DefaultApprovalTimeout
	}
	deadline := time.UnixMilli(a.RequestedAt).Add(timeout)
	if a.State == store.ApprovalPending {
		log.Printf(prefix, "waiting for approval until %s UTC: hero approve %d --env %s (or hero reject)",
			deadline.UTC().Format("2006-01-02 15:04"), run.ID, env)
	}

	poll := d.ApprovalPoll
	if poll == 0 {
		poll = approvalPoll
	}
	for {
		switch a.State {
		case store.ApprovalApproved:
			log.Printf(prefix, "approved by %s%s", a.DecidedBy, because(a.Reason))
			return nil
		case store.ApprovalPending:
		default: // rejected, expired, cancelled
			log.Printf(prefix, "not deploying: %s by %s%s", a.State, a.DecidedBy, because(a.Reason))
			return &outcome{state.Failed, fmt.Sprintf("deploy to %s %s by %s%s", env, a.State, a.DecidedBy, because(a.Reason))}
		}

		if time.Now().After(deadline) {
			a, err = d.decideAsHero(ctx, a.ID, store.ApprovalExpired, fmt.Sprintf("nobody decided within %s", timeout))
		} else if err = sleep(ctx, poll); err == nil {
			a, err = d.DB.Approval(ctx, a.ID)
		}
		if err != nil {
			return d.stopWaiting(ctx, a.ID, env, err)
		}
	}
}

// stopWaiting handles a wait that ended without a decision. A run that a
// person cancelled cancels its approval; a run interrupted by heroci
// stopping leaves it pending for the retry.
func (d Deps) stopWaiting(ctx context.Context, id int64, env string, err error) *outcome {
	if ctx.Err() == nil {
		out := outcome{state.Failed, fmt.Sprintf("deploy to %s: approval: %v", env, err)}
		return &out
	}
	out := stopped(ctx)
	if out.state == state.Cancelled {
		_, _ = d.decideAsHero(context.WithoutCancel(ctx), id, store.ApprovalCancelled, out.reason)
	}
	return &out
}

// decideAsHero records a decision heroci makes itself. If a person decided
// first, their decision is returned instead.
func (d Deps) decideAsHero(ctx context.Context, id int64, to, reason string) (store.Approval, error) {
	a, err := d.DB.DecideApproval(ctx, id, to, "hero", reason)
	if errors.Is(err, store.ErrConflict) {
		return d.DB.Approval(ctx, id)
	}
	return a, err
}

func because(reason string) string {
	if reason == "" {
		return ""
	}
	return ": " + reason
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
