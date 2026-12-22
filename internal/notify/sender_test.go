package notify

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

// fakeChannel remembers event kinds; while down it fails.
type fakeChannel struct {
	mu   sync.Mutex
	down bool
	got  []string
}

func (f *fakeChannel) Send(_ context.Context, e store.Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return errors.New("down")
	}
	f.got = append(f.got, e.Run.Repo+" "+e.Kind)
	return nil
}

func (f *fakeChannel) want(t *testing.T, want ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.got, want) {
		t.Errorf("got %v, want %v", f.got, want)
	}
}

func newSender(t *testing.T, targets ...Target) *Sender {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "hero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return &Sender{DB: db, Targets: targets, Logger: slog.New(slog.DiscardHandler)}
}

func failRun(t *testing.T, db *store.DB, repo string) {
	t.Helper()
	ctx := context.Background()
	id, err := db.CreateRun(ctx, store.NewRun{Repo: repo, Event: "push", Ref: "main", SHA: "abc1234"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []store.Move{{From: state.Queued, To: state.Running}, {From: state.Running, To: state.Failed}} {
		if err := db.MoveRun(ctx, id, m); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSenderRoutesByEventAndRepo(t *testing.T) {
	all, deploys, web := &fakeChannel{}, &fakeChannel{}, &fakeChannel{}
	s := newSender(t,
		Target{Name: "all", Channel: all},
		Target{Name: "deploys", Channel: deploys, Events: []string{store.EventDeployFailed}},
		Target{Name: "web", Channel: web, Repos: []string{"acme/web"}})
	s.Muted = func(repo string) bool { return repo == "acme/shadow" }
	for _, repo := range []string{"acme/app", "acme/web", "acme/shadow"} {
		failRun(t, s.DB, repo)
	}
	for range 2 { // the second time there is nothing left
		s.DeliverDue(context.Background())
	}
	all.want(t, "acme/app run_failed", "acme/web run_failed")
	deploys.want(t)
	web.want(t, "acme/web run_failed")
}

func TestSenderRetriesWithoutHoldingBackOthers(t *testing.T) {
	ctx := context.Background()
	down, up := &fakeChannel{down: true}, &fakeChannel{}
	s := newSender(t, Target{Name: "down", Channel: down}, Target{Name: "up", Channel: up})
	// Failing in the past makes the retry due now.
	s.now = func() time.Time { return time.Now().Add(-time.Hour) }
	failRun(t, s.DB, "acme/app")
	s.DeliverDue(ctx)
	up.want(t, "acme/app run_failed")
	if st, err := s.DB.ChannelStatus(ctx, "down"); err != nil || st.Pending != 1 || st.LastError != "down" {
		t.Errorf("status = %+v, %v", st, err)
	}

	down.down = false
	s.DeliverDue(ctx)
	down.want(t, "acme/app run_failed")
	up.want(t, "acme/app run_failed") // not again
}

func TestSenderGivesUpAfterADay(t *testing.T) {
	ctx := context.Background()
	c := &fakeChannel{}
	s := newSender(t, Target{Name: "team", Channel: c})
	failRun(t, s.DB, "acme/app")
	s.now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	s.DeliverDue(ctx)
	c.want(t)
	if st, err := s.DB.ChannelStatus(ctx, "team"); err != nil || st.Pending != 0 || st.LastError == "" {
		t.Errorf("status = %+v, %v", st, err)
	}
}

func TestNewChannelDoesNotGetOldNews(t *testing.T) {
	s := newSender(t)
	failRun(t, s.DB, "acme/app")
	s.DeliverDue(context.Background())
	c := &fakeChannel{}
	s.Targets = []Target{{Name: "new", Channel: c}}
	s.DeliverDue(context.Background())
	c.want(t)
}

func TestLoopStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := newSender(t, Target{Name: "team", Channel: &fakeChannel{}})
	s.Loop(ctx) // returns
}
