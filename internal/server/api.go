package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/rpc"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/workspace"
)

// canceller stops a running run; *worker.Pool is one.
type canceller interface {
	Cancel(runID int64, by string) bool
}

// api answers the CLI's requests (see package rpc).
type api struct {
	cfg     *Config
	version string
	db      *store.DB
	pool    canceller
	mirrors *workspace.Mirrors
	wake    func()
	logDir  string
	// artifactDir holds artifacts.RunDir folders.
	artifactDir string
	poll        time.Duration // how often to look for changes while waiting
	vault       *vault
	logger      *slog.Logger
	agents      *agentServer // nil without agents: in server.yml
}

// Hello is the reply to "hello".
type Hello struct {
	Version  string `json:"version"`
	Protocol int    `json:"protocol"`
}

// RunDetail is the reply to "runs.get".
type RunDetail struct {
	Run         store.Run          `json:"run"`
	Transitions []store.Transition `json:"transitions"`
	Approvals   []store.Approval   `json:"approvals,omitempty"`
}

// RunID is the parameter of requests about one run.
type RunID struct {
	ID     int64  `json:"id"`
	Reason string `json:"reason,omitempty"` // for changes: why, recorded in the audit trail
}

func (a *api) handle(ctx context.Context, method string, params json.RawMessage, send func(any) error) (any, error) {
	switch method {
	case "hello":
		return Hello{Version: a.version, Protocol: rpc.Version}, nil
	case "doctor":
		return a.doctor(ctx), nil
	case "runs.list":
		var f store.RunFilter
		if err := decode(params, &f); err != nil {
			return nil, err
		}
		runs, err := a.db.ListRuns(ctx, f)
		if runs == nil {
			runs = []store.Run{} // [] rather than null in JSON
		}
		return runs, err
	case "runs.get":
		return withID(params, func(p RunID) (any, error) { return a.get(ctx, p.ID) })
	case "runs.cancel":
		return withID(params, func(p RunID) (any, error) { return a.cancel(ctx, p) })
	case "runs.rerun":
		return withID(params, func(p RunID) (any, error) { return a.rerun(ctx, p) })
	case "runs.trigger":
		var p TriggerParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return a.trigger(ctx, p)
	case "runs.compare":
		var p CompareParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return a.compare(ctx, p)
	case "runs.logs":
		var p LogsParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return a.logs(ctx, p, send)
	}
	if result, ok, err := a.handleDeploys(ctx, method, params); ok {
		return result, err
	}
	if result, ok, err := a.handleSecrets(ctx, method, params); ok {
		return result, err
	}
	if result, ok, err := a.handleArtifacts(ctx, method, params, send); ok {
		return result, err
	}
	if result, ok, err := a.handleApprovals(ctx, method, params); ok {
		return result, err
	}
	if result, ok, err := a.handleNotify(ctx, method, params); ok {
		return result, err
	}
	if result, ok, err := a.handleAgents(ctx, method, params); ok {
		return result, err
	}
	return nil, errcode.New(errcode.UnsupportedRequest, "the server does not know the request %q", method)
}

func decode(params json.RawMessage, v any) error {
	if len(params) == 0 || string(params) == "null" {
		return nil
	}
	if err := json.Unmarshal(params, v); err != nil {
		return errcode.Wrap(errcode.Protocol, err, "bad request parameters")
	}
	return nil
}

func withID(params json.RawMessage, fn func(p RunID) (any, error)) (any, error) {
	var p RunID
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return fn(p)
}

// run reads a run, turning "not found" into a coded error.
func (a *api) run(ctx context.Context, id int64) (store.Run, error) {
	run, err := a.db.Run(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return run, errcode.New(errcode.RunNotFound, "run %d not found", id)
	}
	return run, err
}

func (a *api) get(ctx context.Context, id int64) (RunDetail, error) {
	run, err := a.run(ctx, id)
	if err != nil {
		return RunDetail{}, err
	}
	trail, err := a.db.Transitions(ctx, id)
	if err != nil {
		return RunDetail{}, err
	}
	approvals, err := a.db.RunApprovals(ctx, id)
	return RunDetail{Run: run, Transitions: trail, Approvals: approvals}, err
}

// cancel stops a queued or running run and returns it. A running run is
// asked to stop; cancel waits a little for it, so the reply usually shows
// the final state.
func (a *api) cancel(ctx context.Context, p RunID) (store.Run, error) {
	id, reason, by := p.ID, "cancelled from the CLI", rpc.Actor(ctx)
	if p.Reason != "" {
		reason, by = p.Reason, by+": "+p.Reason
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		run, err := a.run(ctx, id)
		if err != nil {
			return run, err
		}
		switch {
		case run.State.Final():
			return run, errcode.New(errcode.RunFinished, "run %d already finished: %s", id, run.State)
		case run.State == state.Queued:
			err := a.db.MoveRun(ctx, id, store.Move{From: state.Queued, To: state.Cancelled, Actor: rpc.Actor(ctx), Reason: reason})
			if err == nil {
				return a.run(ctx, id)
			}
			if !errors.Is(err, store.ErrConflict) {
				return run, err
			}
			continue // a worker took it just now: cancel it as running
		case run.State == state.Running && a.pool.Cancel(id, by):
			return a.waitFinal(ctx, id, deadline)
		}
		// Running but not in the pool yet or any more, or being recovered:
		// a moment later it is in a state we can act on.
		if time.Now().After(deadline) {
			return run, errcode.New(errcode.Internal, "run %d did not stop in time; try again", id)
		}
		if err := sleep(ctx, a.poll); err != nil {
			return run, err
		}
	}
}

// waitFinal waits until the run is final or the deadline passes, and
// returns the run as it is then.
func (a *api) waitFinal(ctx context.Context, id int64, deadline time.Time) (store.Run, error) {
	for {
		run, err := a.run(ctx, id)
		if err != nil || run.State.Final() || time.Now().After(deadline) {
			return run, err
		}
		if err := sleep(ctx, a.poll); err != nil {
			return run, err
		}
	}
}

// rerun queues a new run of the same commit and returns it.
func (a *api) rerun(ctx context.Context, p RunID) (store.Run, error) {
	old, err := a.run(ctx, p.ID)
	if err != nil {
		return old, err
	}
	if _, ok := a.cfg.Repos[old.Repo]; !ok {
		return old, errcode.New(errcode.ServerConfig, "repository %s is no longer in server.yml", old.Repo)
	}
	newID, err := a.db.CreateRun(ctx, store.NewRun{Repo: old.Repo, Event: old.Event, Ref: old.Ref, Base: old.Base, PR: old.PR, SHA: old.SHA, Before: old.Before, Inputs: old.Inputs, Reason: p.Reason}, rpc.Actor(ctx))
	if err != nil {
		return old, err
	}
	a.wake()
	return a.run(ctx, newID)
}

// TriggerParams is the parameter of "runs.trigger".
type TriggerParams struct {
	Repo   string            `json:"repo"`   // owner/name, as in server.yml
	Branch string            `json:"branch"` // run the commit this branch points to now
	Reason string            `json:"reason,omitempty"`
	Inputs map[string]string `json:"inputs,omitempty"` // checked against hero.yml when the run starts
}

// trigger fetches the repository, and queues a manual run of the commit
// the branch points to. Manual runs ignore hero.yml's `on:`.
func (a *api) trigger(ctx context.Context, p TriggerParams) (store.Run, error) {
	url, ok := a.cfg.CloneURL(p.Repo)
	if !ok {
		return store.Run{}, errcode.New(errcode.ServerConfig, "repository %q is not in server.yml", p.Repo)
	}
	if err := a.mirrors.Sync(ctx, p.Repo, url); err != nil {
		return store.Run{}, err
	}
	sha, err := a.mirrors.Resolve(ctx, p.Repo, p.Branch)
	if err != nil {
		return store.Run{}, errcode.Wrap(errcode.Usage, err, "cannot run %s", p.Repo)
	}
	id, err := a.db.CreateRun(ctx, store.NewRun{Repo: p.Repo, Event: pipeline.EventManual, Ref: p.Branch, SHA: sha, Inputs: p.Inputs, Reason: p.Reason}, rpc.Actor(ctx))
	if err != nil {
		return store.Run{}, err
	}
	a.wake()
	return a.run(ctx, id)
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
