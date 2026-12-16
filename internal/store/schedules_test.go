package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestScheduleChecks(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	if _, ok, err := db.ScheduleChecked(ctx, "o/r"); ok || err != nil {
		t.Fatalf("never checked: ok=%v err=%v", ok, err)
	}

	first := time.UnixMilli(1_000_000)
	if _, err := db.RecordScheduleCheck(ctx, ScheduleCheck{Repo: "o/r", At: first}); err != nil {
		t.Fatal(err)
	}
	second := first.Add(time.Minute)
	run := &NewRun{Repo: "o/r", Event: "schedule", Ref: "main", SHA: "abc"}
	id, err := db.RecordScheduleCheck(ctx, ScheduleCheck{Repo: "o/r", Previous: first, At: second, Run: run})
	if err != nil || id == 0 {
		t.Fatalf("queue: id=%d err=%v", id, err)
	}
	// A second scheduler, or a retry after a crash, with the old time: no run.
	if _, err := db.RecordScheduleCheck(ctx, ScheduleCheck{Repo: "o/r", Previous: first, At: second, Run: run}); !errors.Is(err, ErrConflict) {
		t.Errorf("stale check: err = %v, want ErrConflict", err)
	}
	if got, _, _ := db.ScheduleChecked(ctx, "o/r"); !got.Equal(second) {
		t.Errorf("checked = %v, want %v", got, second)
	}
	if runs, _ := db.RunsInState(ctx, "queued"); len(runs) != 1 {
		t.Errorf("queued runs = %d, want 1", len(runs))
	}
}
