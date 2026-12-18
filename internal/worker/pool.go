package worker

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

// pollInterval is how often idle workers look at the queue even without a
// Wake, as a safety net: no queued run can wait forever.
const pollInterval = 2 * time.Second

// Pool is a fixed number of workers taking runs from the queue.
type Pool struct {
	deps    Deps
	workers int
	logger  *slog.Logger
	wake    chan struct{}

	mu      sync.Mutex
	running map[int64]context.CancelCauseFunc // run ID → stops that run
}

// NewPool returns a pool of n workers.
func NewPool(deps Deps, n int, logger *slog.Logger) *Pool {
	n = max(n, 1)
	p := &Pool{
		deps:    deps,
		workers: n,
		logger:  logger,
		wake:    make(chan struct{}, n),
		running: map[int64]context.CancelCauseFunc{},
	}
	p.deps.groups = newGroups(p.Cancel)
	return p
}

// Cancel stops a run this pool is executing; it is then recorded as
// cancelled. It reports false if the run is not running here.
func (p *Pool) Cancel(runID int64, by string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	cancel, ok := p.running[runID]
	if ok {
		cancel(&cancelRequest{by: by})
	}
	return ok
}

// track registers a run's cancel function while it executes.
func (p *Pool) track(runID int64, cancel context.CancelCauseFunc) (untrack func()) {
	p.mu.Lock()
	p.running[runID] = cancel
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		delete(p.running, runID)
		p.mu.Unlock()
	}
}

// Wake tells idle workers that a run was queued. It never blocks.
func (p *Pool) Wake() {
	select {
	case p.wake <- struct{}{}:
	default: // enough wake-ups are already pending
	}
}

// Run starts the workers and returns once all of them have stopped.
//
// Shutdown has two steps, so it can be graceful: when stop is done,
// workers take no new runs but let running ones finish; when kill is done,
// running pipelines are cancelled and recorded as interrupted.
func (p *Pool) Run(stop, kill context.Context) {
	var wg sync.WaitGroup
	for i := range p.workers {
		wg.Go(func() { p.loop(stop, kill, fmt.Sprintf("worker-%d", i+1)) })
	}
	wg.Wait()
}

func (p *Pool) loop(stop, kill context.Context, name string) {
	for stop.Err() == nil {
		run, ok, err := p.deps.DB.ClaimNextRun(kill, name)
		switch {
		case err != nil:
			p.logger.Error("claim run", "worker", name, "err", err)
			p.idle(stop)
		case !ok:
			p.idle(stop)
		default:
			p.process(kill, name, run)
		}
	}
}

// idle waits for a Wake, the poll interval, or stop.
func (p *Pool) idle(stop context.Context) {
	timer := time.NewTimer(pollInterval)
	defer timer.Stop()
	select {
	case <-p.wake:
	case <-timer.C:
	case <-stop.Done():
	}
}

func (p *Pool) process(kill context.Context, name string, run store.Run) {
	p.logger.Info("run started", "worker", name, "run", run.ID, "repo", run.Repo, "sha", run.SHA, "attempt", run.Attempt)
	runCtx, stopRun := context.WithCancelCause(kill)
	untrack := p.track(run.ID, stopRun)
	result := p.deps.execute(runCtx, run)
	untrack()
	stopRun(nil)

	// Record the outcome even when killed: the run must not stay "running".
	ctx, cancel := context.WithTimeout(context.WithoutCancel(kill), 10*time.Second)
	defer cancel()
	move := store.Move{From: state.Running, To: result.state, Actor: name, Reason: result.reason}
	if err := p.deps.DB.MoveRun(ctx, run.ID, move); err != nil {
		// Recovery at the next start will find it running and handle it.
		p.logger.Error("record run outcome", "run", run.ID, "outcome", result.state, "err", err)
		return
	}
	p.logger.Info("run finished", "worker", name, "run", run.ID, "outcome", result.state, "reason", result.reason)
}
