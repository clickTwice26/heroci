package worker

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

// Concurrency groups. Each group has at most one active run and one
// waiting run; the waiting run is always the newest. This matches GitHub
// Actions: a burst of pushes ends with the newest commit built, not all of
// them in turn.
//
// "Newer" means a higher run ID, so the order does not depend on which
// worker claimed a run first. All runs execute in this process, so the
// groups live in memory: after a restart, recovered runs simply enter
// their group again.

// groups coordinates concurrency groups. The zero value is not usable;
// use newGroups.
type groups struct {
	cancel func(runID int64, by string) bool // stops a run; Pool.Cancel

	mu sync.Mutex
	m  map[string]*group
}

type group struct {
	active  int64         // run ID; 0 when free
	waiting int64         // run ID; 0 when none
	ready   chan struct{} // closed when waiting becomes active
}

func newGroups(cancel func(runID int64, by string) bool) *groups {
	return &groups{cancel: cancel, m: map[string]*group{}}
}

// enter waits until run may run in group key, and returns the function
// that leaves the group. With cancelInProgress, an older active run is
// cancelled instead of waited for. An error means run was superseded by a
// newer one, or ctx ended while waiting; run must not start then.
func (g *groups) enter(ctx context.Context, key string, run int64, cancelInProgress bool, logf func(string, ...any)) (leave func(), err error) {
	g.mu.Lock()
	grp := g.m[key]
	if grp == nil {
		grp = &group{}
		g.m[key] = grp
	}
	switch {
	case grp.active == 0:
		grp.active = run
		g.mu.Unlock()
		return g.leaver(key, run), nil
	case grp.active > run || grp.waiting > run:
		g.mu.Unlock()
		return nil, fmt.Errorf("superseded by a newer run in concurrency group %q", key)
	}

	by := fmt.Sprintf("run %d (concurrency group %q)", run, key)
	if grp.waiting != 0 {
		g.cancel(grp.waiting, by)
	}
	grp.waiting = run
	grp.ready = make(chan struct{})
	ready, active := grp.ready, grp.active
	g.mu.Unlock()

	if cancelInProgress {
		logf("cancelling run %d: it is in concurrency group %q", active, key)
		g.cancel(active, by)
	} else {
		logf("waiting for run %d to finish: concurrency group %q", active, key)
	}

	select {
	case <-ready:
		return g.leaver(key, run), nil
	case <-ctx.Done():
		g.mu.Lock()
		promoted := grp.active == run // ready closed as ctx ended
		if grp.waiting == run {
			grp.waiting = 0
		}
		g.mu.Unlock()
		if promoted {
			g.leaver(key, run)()
		}
		return nil, context.Cause(ctx)
	}
}

// leaver returns the function that lets the waiting run of key go next.
// Calling it more than once is safe.
func (g *groups) leaver(key string, run int64) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			defer g.mu.Unlock()
			grp := g.m[key]
			if grp == nil || grp.active != run {
				return
			}
			grp.active = 0
			if grp.waiting != 0 {
				grp.active, grp.waiting = grp.waiting, 0
				close(grp.ready)
				return
			}
			delete(g.m, key)
		})
	}
}

// groupName fills in ${branch}, ${event} and ${repo} in a concurrency
// group, and scopes it to the repository so two repositories never share
// a group by accident.
func groupName(pattern, repo, branch, event string) string {
	name := strings.NewReplacer("${branch}", branch, "${event}", event, "${repo}", repo).Replace(pattern)
	return repo + ":" + name
}
