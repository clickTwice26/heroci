package store

import (
	"context"
	"testing"

	"github.com/clickTwice26/heroci/internal/state"
)

func TestReportsOutbox(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	runID := createRun(t, db)

	due, err := db.DueReports(ctx, 10)
	if err != nil || len(due) != 1 || due[0].RunID != runID {
		t.Fatalf("after create: %+v, %v", due, err)
	}
	// The run changes while the report is being sent: it stays pending.
	sending := due[0]
	if err := db.MoveRun(ctx, runID, Move{From: state.Queued, To: state.Running, Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	if err := db.ReportDone(ctx, sending); err != nil {
		t.Fatal(err)
	}
	due, _ = db.DueReports(ctx, 10)
	if len(due) != 1 || due[0].Version != sending.Version+1 {
		t.Fatalf("after a concurrent change: %+v", due)
	}
	if err := db.ReportDone(ctx, due[0]); err != nil {
		t.Fatal(err)
	}
	if due, _ := db.DueReports(ctx, 10); len(due) != 0 {
		t.Errorf("after delivery: %+v", due)
	}

	// A failed delivery waits; a state change does not cut the backoff.
	if err := db.MoveRun(ctx, runID, Move{From: state.Running, To: state.Success, Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	due, _ = db.DueReports(ctx, 10)
	if err := db.ReportFailed(ctx, due[0], now()+60_000, "502"); err != nil {
		t.Fatal(err)
	}
	if due, _ := db.DueReports(ctx, 10); len(due) != 0 {
		t.Errorf("retried before its time: %+v", due)
	}
}

func TestCheckID(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	runID := createRun(t, db)
	if _, ok, err := db.CheckID(ctx, runID); ok || err != nil {
		t.Fatalf("before: %v, %v", ok, err)
	}
	if err := db.SetCheckID(ctx, runID, 99); err != nil {
		t.Fatal(err)
	}
	if id, ok, _ := db.CheckID(ctx, runID); !ok || id != 99 {
		t.Errorf("check id = %d, %v", id, ok)
	}
}
