package server

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/rpc"
	"github.com/clickTwice26/heroci/internal/store"
)

// ApprovalsParams is the parameter of "approvals.list": every pending
// approval, or all of one run's.
type ApprovalsParams struct {
	Run int64 `json:"run,omitempty"`
}

// DecideParams is the parameter of "approvals.decide".
type DecideParams struct {
	Run     int64  `json:"run"`
	Env     string `json:"env,omitempty"` // needed when the run waits for more than one
	Approve bool   `json:"approve"`       // false: reject
	Reason  string `json:"reason,omitempty"`
}

func (a *api) handleApprovals(ctx context.Context, method string, params json.RawMessage) (any, bool, error) {
	switch method {
	case "approvals.list":
		var p ApprovalsParams
		if err := decode(params, &p); err != nil {
			return nil, true, err
		}
		list, err := a.listApprovals(ctx, p)
		return list, true, err
	case "approvals.decide":
		var p DecideParams
		if err := decode(params, &p); err != nil {
			return nil, true, err
		}
		approval, err := a.decide(ctx, p)
		return approval, true, err
	}
	return nil, false, nil
}

func (a *api) listApprovals(ctx context.Context, p ApprovalsParams) ([]store.Approval, error) {
	var list []store.Approval
	var err error
	if p.Run != 0 {
		if _, err := a.run(ctx, p.Run); err != nil {
			return nil, err
		}
		list, err = a.db.RunApprovals(ctx, p.Run)
	} else {
		list, err = a.db.PendingApprovals(ctx)
	}
	if list == nil {
		list = []store.Approval{}
	}
	return list, err
}

// decide approves or rejects the pending approval of a run. The person
// deciding is the CLI's SSH user, recorded with the decision.
func (a *api) decide(ctx context.Context, p DecideParams) (store.Approval, error) {
	if _, err := a.run(ctx, p.Run); err != nil {
		return store.Approval{}, err
	}
	all, err := a.db.RunApprovals(ctx, p.Run)
	if err != nil {
		return store.Approval{}, err
	}
	var pending []store.Approval
	for _, ap := range all {
		if ap.State == store.ApprovalPending && (p.Env == "" || ap.Env == p.Env) {
			pending = append(pending, ap)
		}
	}
	switch {
	case len(pending) == 0:
		for _, ap := range all {
			if ap.Env == p.Env || (p.Env == "" && len(all) == 1) {
				return store.Approval{}, errcode.New(errcode.ApprovalDecided, "the deploy of run %d to %s was already %s by %s", p.Run, ap.Env, ap.State, ap.DecidedBy)
			}
		}
		return store.Approval{}, errcode.New(errcode.ApprovalNotFound, "run %d is not waiting for an approval%s", p.Run, forEnv(p.Env))
	case len(pending) > 1:
		return store.Approval{}, errcode.New(errcode.ApprovalNotFound, "run %d waits for more than one approval; give --env", p.Run)
	}

	to := store.ApprovalRejected
	if p.Approve {
		to = store.ApprovalApproved
	}
	decided, err := a.db.DecideApproval(ctx, pending[0].ID, to, rpc.Actor(ctx), p.Reason)
	if errors.Is(err, store.ErrConflict) {
		return store.Approval{}, errcode.New(errcode.ApprovalDecided, "someone decided first")
	}
	if err == nil {
		a.logger.Info("deploy "+to, "run", p.Run, "env", decided.Env, "by", decided.DecidedBy, "reason", p.Reason)
	}
	return decided, err
}

func forEnv(env string) string {
	if env == "" {
		return ""
	}
	return " of " + env
}
