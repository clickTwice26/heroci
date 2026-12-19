package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/clickTwice26/heroci/internal/agentapi"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/store"
)

// dispatcher hands jobs to hero agents. It keeps tasks in memory: if the
// server stops, its runs are retried after the restart (worker.Recover),
// and agents drop the jobs the new server does not know.
type dispatcher struct {
	db *store.DB

	mu      sync.Mutex
	tasks   map[string]*task // queued or running, by ID
	queue   []*task          // not yet claimed, oldest first
	changed chan struct{}    // closed and replaced when a task is queued
	now     func() time.Time
}

// task is one job waiting for or running on an agent.
type task struct {
	wire  agentapi.Task
	opts  runner.Options // the server side: workspace and log
	agent string         // "" until claimed
	seen  time.Time      // claimed, or last log post
	done  chan agentapi.Result
}

func newDispatcher(db *store.DB) *dispatcher {
	return &dispatcher{db: db, tasks: map[string]*task{}, changed: make(chan struct{}), now: time.Now}
}

// Run runs job on an agent whose labels match, and waits for it. It is
// runner.Options.Remote for the jobs of run.
func (d *dispatcher) Run(ctx context.Context, run store.Run, job *pipeline.Job, opts runner.Options) (runner.Status, map[string]string, error) {
	if err := d.someAgentCan(ctx, job.RunsOn); err != nil {
		opts.Log.Printf(job.ID, "✗ %v", err)
		return runner.Failed, nil, err
	}
	t := &task{opts: opts, done: make(chan agentapi.Result, 1), wire: agentapi.Task{
		ID: newTaskID(), RunID: run.ID, Repo: run.Repo, Job: *job, Event: opts.Event,
		Info: opts.Info, Inputs: opts.Inputs, Secrets: pick(opts.Secrets, job.Secrets), Env: opts.JobEnv,
	}}
	opts.Log.Printf(job.ID, "waiting for an agent with labels %v", job.RunsOn)
	d.add(t)
	defer d.remove(t.wire.ID)

	check := time.NewTicker(agentapi.Heartbeat)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			// The agent's next log post gets 410 and stops the job.
			return runner.Cancelled, nil, ctx.Err()
		case r := <-t.done:
			var err error
			if r.Error != "" {
				err = fmt.Errorf("on agent %s: %s", d.agentOf(t), r.Error)
			}
			return r.Status, r.Outputs, err
		case <-check.C:
			if agent, lost := d.lost(t); lost {
				err := errcode.New(errcode.NoRunner, "agent %s stopped answering", agent)
				opts.Log.Printf(job.ID, "✗ %v", err)
				return runner.Failed, nil, err
			}
		}
	}
}

// someAgentCan fails fast when no active agent has the labels, instead
// of waiting until the job times out.
func (d *dispatcher) someAgentCan(ctx context.Context, wanted []string) error {
	agents, err := d.db.Agents(ctx)
	if err != nil {
		return err
	}
	for _, a := range agents {
		if a.State == store.AgentActive && runner.HasLabels(a.Labels, wanted) {
			return nil
		}
	}
	return errcode.New(errcode.NoRunner, "no machine has the labels %v: not the server, and no active agent", wanted)
}

func (d *dispatcher) add(t *task) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.tasks[t.wire.ID] = t
	d.queue = append(d.queue, t)
	close(d.changed)
	d.changed = make(chan struct{})
}

func (d *dispatcher) remove(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.tasks, id)
	d.queue = slices.DeleteFunc(d.queue, func(t *task) bool { return t.wire.ID == id })
}

// claim waits up to agentapi.ClaimWait for a task the agent can run, and
// gives it to the agent. It returns nil when there is none.
func (d *dispatcher) claim(ctx context.Context, agent store.Agent) *task {
	timer := time.NewTimer(agentapi.ClaimWait)
	defer timer.Stop()
	for {
		d.mu.Lock()
		for i, t := range d.queue {
			if runner.HasLabels(agent.Labels, t.wire.Job.RunsOn) {
				d.queue = slices.Delete(d.queue, i, i+1)
				t.agent, t.seen = agent.Name, d.now()
				d.mu.Unlock()
				t.opts.Log.Printf(t.wire.Job.ID, "running on agent %s", agent.Name)
				return t
			}
		}
		changed := d.changed
		d.mu.Unlock()
		select {
		case <-changed:
		case <-timer.C:
			return nil
		case <-ctx.Done():
			return nil
		}
	}
}

// task returns the task id if agent is running it, and records that the
// agent is alive.
func (d *dispatcher) task(id, agent string) (*task, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t, ok := d.tasks[id]
	if !ok || t.agent != agent {
		return nil, false
	}
	t.seen = d.now()
	return t, true
}

// lost reports whether the agent running t stopped posting.
func (d *dispatcher) lost(t *task) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return t.agent, t.agent != "" && d.now().Sub(t.seen) > agentapi.LostAfter
}

func (d *dispatcher) agentOf(t *task) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return t.agent
}

// finish delivers an agent's result; false if the task is gone.
func (d *dispatcher) finish(id, agent string, r agentapi.Result) bool {
	t, ok := d.task(id, agent)
	if !ok {
		return false
	}
	select {
	case t.done <- r:
	default: // a result was already delivered
	}
	return true
}

// pick returns only the named values.
func pick(values map[string]string, names []string) map[string]string {
	out := map[string]string{}
	for _, name := range names {
		if v, ok := values[name]; ok {
			out[name] = v
		}
	}
	return maps.Clone(out)
}

func newTaskID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
