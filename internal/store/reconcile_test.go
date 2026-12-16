package store

import (
	"context"
	"testing"
)

func TestReconcileHelpers(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	push := func(ref, sha string) {
		if _, err := db.CreateRun(ctx, NewRun{Repo: "acme/app", Event: "push", Ref: ref, SHA: sha}, "test"); err != nil {
			t.Fatal(err)
		}
	}
	push("main", "a1")
	push("main", "a2")
	push("dev", "d1")
	_, _ = db.CreateRun(ctx, NewRun{Repo: "acme/app", Event: "manual", Ref: "exp", SHA: "e1"}, "test")

	heads, err := db.BuiltBranches(ctx, "acme/app")
	if err != nil || len(heads) != 2 || heads["main"] != "a2" || heads["dev"] != "d1" {
		t.Fatalf("heads = %v, %v", heads, err)
	}

	if _, ok, err := db.QueueMissedPush(ctx, NewRun{Repo: "acme/app", Ref: "main", SHA: "a2"}); ok || err != nil {
		t.Errorf("already built push queued again: %v, %v", ok, err)
	}
	if _, ok, err := db.QueueMissedPush(ctx, NewRun{Repo: "acme/app", Ref: "main", SHA: "a3"}); !ok || err != nil {
		t.Errorf("missed push not queued: %v, %v", ok, err)
	}

	// The late webhook for a3 creates nothing.
	ids, dup, err := db.AcceptDelivery(ctx, Delivery{ID: "late"}, []NewRun{{Repo: "acme/app", Event: "push", Ref: "main", SHA: "a3"}})
	if err != nil || dup || len(ids) != 0 {
		t.Errorf("late webhook: ids %v, dup %v, %v", ids, dup, err)
	}
}
