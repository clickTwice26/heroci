package notify

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/clickTwice26/heroci/internal/store"
)

// Retry policy. Every failure is retried, even one that looks permanent:
// after fixing a wrong URL or password, the day's messages still arrive.
const (
	pollEvery    = 2 * time.Second
	firstBackoff = 5 * time.Second
	maxBackoff   = 30 * time.Minute
	giveUpAfter  = 24 * time.Hour
	batch        = 20
)

// Target is a channel and what it wants to hear about.
type Target struct {
	Name    string
	Channel Channel
	Events  []string // event kinds; empty: all
	Repos   []string // empty: all
}

func (t Target) wants(e store.Event) bool {
	return (len(t.Events) == 0 || slices.Contains(t.Events, e.Kind)) &&
		(len(t.Repos) == 0 || slices.Contains(t.Repos, e.Run.Repo))
}

// Sender delivers events to the targets.
type Sender struct {
	DB      *store.DB
	Targets []Target
	Muted   func(repo string) bool // repositories nobody hears about; nil: none
	Logger  *slog.Logger

	now func() time.Time // tests replace it
}

// Loop queues and delivers notifications until ctx is done. Each target
// has its own loop, so a slow one does not delay the others. Without
// targets it still marks events as seen: a channel added later starts
// with what happens then, not with old news.
func (s *Sender) Loop(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { every(ctx, pollEvery, s.queue) })
	for _, t := range s.Targets {
		wg.Go(func() { every(ctx, pollEvery, func(ctx context.Context) { s.deliver(ctx, t) }) })
	}
	wg.Wait()
}

// DeliverDue queues new events and delivers everything that is due once.
func (s *Sender) DeliverDue(ctx context.Context) {
	s.queue(ctx)
	var wg sync.WaitGroup
	for _, t := range s.Targets {
		wg.Go(func() { s.deliver(ctx, t) })
	}
	wg.Wait()
}

func every(ctx context.Context, d time.Duration, do func(context.Context)) {
	ticker := time.NewTicker(d)
	defer ticker.Stop()
	for {
		do(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// queue turns new events into notifications for the targets that want them.
func (s *Sender) queue(ctx context.Context) {
	for ctx.Err() == nil {
		events, err := s.DB.UnqueuedEvents(ctx, batch)
		if err != nil {
			s.logError(ctx, "read new events", err)
			return
		}
		for _, e := range events {
			var names []string
			for _, t := range s.Targets {
				if t.wants(e) && (s.Muted == nil || !s.Muted(e.Run.Repo)) {
					names = append(names, t.Name)
				}
			}
			if err := s.DB.QueueEvent(ctx, e.ID, names); err != nil {
				s.logError(ctx, "queue notifications", err)
				return
			}
		}
		if len(events) < batch {
			return
		}
	}
}

func (s *Sender) deliver(ctx context.Context, t Target) {
	due, err := s.DB.DueNotifications(ctx, t.Name, batch)
	if err != nil {
		s.logError(ctx, "read the notification outbox", err)
		return
	}
	for _, n := range due {
		if ctx.Err() != nil {
			return
		}
		if err := s.deliverOne(ctx, t, n); err != nil {
			s.logError(ctx, "record a notification", err)
			return
		}
	}
}

// deliverOne sends one notification. It returns an error only when the
// result could not be recorded.
func (s *Sender) deliverOne(ctx context.Context, t Target, n store.Notification) error {
	clock := time.Now
	if s.now != nil {
		clock = s.now
	}
	log := s.Logger.With("channel", t.Name, "event", n.Event.Kind, "run", n.Event.Run.ID, "attempts", n.Attempts+1)
	if clock().Sub(time.UnixMilli(n.Event.At)) > giveUpAfter {
		log.Error("notification given up: a day old")
		return s.DB.NotificationFailed(ctx, n.ID, 0, "gave up: not delivered within a day")
	}
	err := t.Channel.Send(ctx, n.Event)
	switch {
	case err == nil:
		return s.DB.NotificationSent(ctx, n.ID)
	case ctx.Err() != nil:
		return nil // stopped, not failed: the next start sends it
	}
	log.Warn("notification failed, will retry", "err", err)
	wait := min(firstBackoff<<min(n.Attempts, 20), maxBackoff)
	wait += rand.N(wait / 5) //nolint:gosec // jitter, not security
	return s.DB.NotificationFailed(ctx, n.ID, clock().Add(wait).UnixMilli(), err.Error())
}

// logError logs err, unless it only says that ctx is done.
func (s *Sender) logError(ctx context.Context, msg string, err error) {
	if ctx.Err() == nil {
		s.Logger.Error(msg, "err", err)
	}
}
