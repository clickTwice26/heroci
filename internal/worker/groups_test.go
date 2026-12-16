package worker

import (
	"context"
	"sync"
	"testing"
	"time"
)

// fakeRuns hands out run contexts and cancels them like Pool.Cancel.
type fakeRuns struct {
	mu      sync.Mutex
	cancels map[int64]context.CancelCauseFunc
}

func (f *fakeRuns) ctx(t *testing.T, run int64) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancelCause(t.Context())
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cancels == nil {
		f.cancels = map[int64]context.CancelCauseFunc{}
	}
	f.cancels[run] = cancel
	return ctx
}

func (f *fakeRuns) cancel(run int64, by string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.cancels[run]; ok {
		c(&cancelRequest{by: by})
	}
	return true
}

func nolog(string, ...any) {}

// enterAsync enters in the background and reports the result.
func enterAsync(g *groups, ctx context.Context, run int64, cancelInProgress bool) chan error {
	done := make(chan error, 1)
	go func() {
		leave, err := g.enter(ctx, "k", run, cancelInProgress, nolog)
		if err == nil {
			defer leave()
		}
		done <- err
	}()
	return done
}

func entered(t *testing.T, done chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("enter never returned")
		return nil
	}
}

func TestGroupNewerRunWaits(t *testing.T) {
	runs := &fakeRuns{}
	g := newGroups(runs.cancel)
	leave1, err := g.enter(runs.ctx(t, 1), "k", 1, false, nolog)
	if err != nil {
		t.Fatal(err)
	}
	second := enterAsync(g, runs.ctx(t, 2), 2, false)
	select {
	case <-second:
		t.Fatal("run 2 started while run 1 was active")
	case <-time.After(50 * time.Millisecond):
	}
	leave1()
	if err := entered(t, second); err != nil {
		t.Fatalf("run 2: %v", err)
	}
}

func TestGroupNewestWaitingRunWins(t *testing.T) {
	runs := &fakeRuns{}
	g := newGroups(runs.cancel)
	leave1, _ := g.enter(runs.ctx(t, 1), "k", 1, false, nolog)
	second := enterAsync(g, runs.ctx(t, 2), 2, false)
	time.Sleep(20 * time.Millisecond) // let run 2 start waiting
	third := enterAsync(g, runs.ctx(t, 3), 3, false)

	if err := entered(t, second); err == nil {
		t.Fatal("run 2 should be cancelled by run 3")
	}
	leave1()
	if err := entered(t, third); err != nil {
		t.Fatalf("run 3: %v", err)
	}
}

func TestGroupCancelInProgress(t *testing.T) {
	runs := &fakeRuns{}
	g := newGroups(runs.cancel)
	ctx1 := runs.ctx(t, 1)
	leave1, _ := g.enter(ctx1, "k", 1, true, nolog)
	second := enterAsync(g, runs.ctx(t, 2), 2, true)

	<-ctx1.Done() // run 1 is told to stop...
	leave1()      // ...and leaves when it has
	if err := entered(t, second); err != nil {
		t.Fatalf("run 2: %v", err)
	}
}

func TestGroupOlderRunArrivingLateIsSuperseded(t *testing.T) {
	runs := &fakeRuns{}
	g := newGroups(runs.cancel)
	leave, _ := g.enter(runs.ctx(t, 5), "k", 5, false, nolog)
	defer leave()
	if _, err := g.enter(runs.ctx(t, 4), "k", 4, false, nolog); err == nil {
		t.Error("run 4 started after run 5")
	}
}

func TestGroupsAreIndependent(t *testing.T) {
	runs := &fakeRuns{}
	g := newGroups(runs.cancel)
	leave1, _ := g.enter(runs.ctx(t, 1), "a", 1, false, nolog)
	defer leave1()
	leave2, err := g.enter(runs.ctx(t, 2), "b", 2, false, nolog)
	if err != nil {
		t.Fatalf("another group must not wait: %v", err)
	}
	leave2()
}

func TestGroupName(t *testing.T) {
	got := groupName("deploy-${branch}-${event}", "o/r", "main", "push")
	if got != "o/r:deploy-main-push" {
		t.Errorf("groupName = %q", got)
	}
}
