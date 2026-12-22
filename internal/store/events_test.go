package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/state"
)

// finishRun queues a run of main and moves it to a final state.
func finishRun(t *testing.T, db *DB, to state.Run) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := db.CreateRun(ctx, NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: "abc1234"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	startRun(t, db, id)
	endRun(t, db, id, to)
	return id
}

func startRun(t *testing.T, db *DB, id int64) {
	t.Helper()
	if err := db.MoveRun(context.Background(), id, Move{From: state.Queued, To: state.Running, Actor: "test"}); err != nil {
		t.Fatal(err)
	}
}

func endRun(t *testing.T, db *DB, id int64, to state.Run) {
	t.Helper()
	if err := db.MoveRun(context.Background(), id, Move{From: state.Running, To: to, Actor: "test", Reason: "why"}); err != nil {
		t.Fatal(err)
	}
}

// kinds returns the kinds of the unqueued events, and queues them.
func kinds(t *testing.T, db *DB) []string {
	t.Helper()
	ctx := context.Background()
	events, err := db.UnqueuedEvents(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	list := []string{}
	for _, e := range events {
		list = append(list, e.Kind)
		if err := db.QueueEvent(ctx, e.ID, nil); err != nil {
			t.Fatal(err)
		}
	}
	return list
}

func wantKinds(t *testing.T, db *DB, want ...string) {
	t.Helper()
	if got := kinds(t, db); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

func TestRunEvents(t *testing.T) {
	db := openTest(t)
	finishRun(t, db, state.Success)
	wantKinds(t, db) // the usual case is not news
	finishRun(t, db, state.Failed)
	wantKinds(t, db, EventRunFailed)
	finishRun(t, db, state.Cancelled)
	finishRun(t, db, state.Success)
	wantKinds(t, db, EventRunRecovered)
	finishRun(t, db, state.Success)
	wantKinds(t, db)
}

func TestDeployEvents(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	id, err := db.CreateRun(ctx, NewRun{Repo: "acme/app", Event: "push", Ref: "main", SHA: "abc1234"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	startRun(t, db, id)
	n := NewDeploy{RunID: id, Repo: "acme/app", Env: "production", SHA: "abc1234"}
	for _, end := range []string{DeploySuccess, DeployRolledBack} {
		d, err := db.StartDeploy(ctx, n)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.FinishDeploy(ctx, d.ID, end, "health check failed"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.SkipDeploy(ctx, n, "frozen"); err != nil {
		t.Fatal(err)
	}
	endRun(t, db, id, state.Failed) // told already, by the rollback
	wantKinds(t, db, EventDeploySucceeded, EventDeployRolledBack, EventDeploySkipped)
}

func TestApprovalEventIsSentOnce(t *testing.T) {
	db := openTest(t)
	id := finishRun(t, db, state.Success)
	for range 2 { // a retried run asks again
		if _, err := db.RequestApproval(context.Background(), id, "acme/app", "production", "abc1234"); err != nil {
			t.Fatal(err)
		}
	}
	wantKinds(t, db, EventApprovalWaiting)
}

func TestNotificationOutbox(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	finishRun(t, db, state.Failed)
	events, err := db.UnqueuedEvents(ctx, 10)
	if err != nil || len(events) != 1 || events[0].Run.Repo != "acme/app" || events[0].Detail != "why" {
		t.Fatalf("events = %+v, %v", events, err)
	}
	for range 2 { // queueing twice, as after a crash, sends once
		if err := db.QueueEvent(ctx, events[0].ID, []string{"team", "ops"}); err != nil {
			t.Fatal(err)
		}
	}
	due := func(channel string) []Notification {
		list, err := db.DueNotifications(ctx, channel, 10)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	team := due("team")
	if len(team) != 1 || len(due("ops")) != 1 {
		t.Fatalf("due: team %v, ops %v", team, due("ops"))
	}
	if err := db.NotificationFailed(ctx, team[0].ID, time.Now().Add(time.Hour).UnixMilli(), "down"); err != nil {
		t.Fatal(err)
	}
	if len(due("team")) != 0 {
		t.Error("a failed notification is due before its retry time")
	}
	if s, err := db.ChannelStatus(ctx, "team"); err != nil || s.Pending != 1 || s.LastError != "down" {
		t.Errorf("status after a failure = %+v, %v", s, err)
	}
	if err := db.NotificationSent(ctx, team[0].ID); err != nil {
		t.Fatal(err)
	}
	if s, err := db.ChannelStatus(ctx, "team"); err != nil || s.Pending != 0 || s.LastError != "" || s.LastSent == 0 {
		t.Errorf("status after sending = %+v, %v", s, err)
	}
	if s, err := db.ChannelStatus(ctx, "nobody"); err != nil || s != (ChannelStatus{}) {
		t.Errorf("status of an unused channel = %+v, %v", s, err)
	}
}
