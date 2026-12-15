package store

import (
	"context"
	"testing"

	"github.com/clickTwice26/heroci/internal/state"
)

func TestAcceptDeliveryIsIdempotent(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	d := Delivery{ID: "d-1", Event: "push", ReceivedAt: 1, Result: "queued"}
	runs := []NewRun{{Repo: "acme/app", Event: "push", Ref: "main", SHA: "abc"}}

	ids, duplicate, err := db.AcceptDelivery(ctx, d, runs)
	if err != nil || duplicate || len(ids) != 1 {
		t.Fatalf("first: ids=%v duplicate=%v err=%v", ids, duplicate, err)
	}

	ids, duplicate, err = db.AcceptDelivery(ctx, d, runs)
	if err != nil || !duplicate || len(ids) != 0 {
		t.Fatalf("second: ids=%v duplicate=%v err=%v", ids, duplicate, err)
	}

	queued, err := db.RunsInState(ctx, state.Queued)
	if err != nil || len(queued) != 1 {
		t.Fatalf("queued runs = %d, %v; want exactly 1", len(queued), err)
	}
	trail, _ := db.Transitions(ctx, queued[0].ID)
	if len(trail) != 1 || trail[0].Actor != "webhook:d-1" {
		t.Errorf("audit trail = %+v", trail)
	}
}
