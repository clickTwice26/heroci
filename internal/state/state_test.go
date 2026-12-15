package state

import "testing"

var all = []Run{Queued, Running, Interrupted, Success, Failed, Cancelled, Skipped}

func TestAllowedMoves(t *testing.T) {
	allowed := map[[2]Run]bool{
		{Queued, Running}: true, {Queued, Cancelled}: true,
		{Running, Success}: true, {Running, Failed}: true, {Running, Cancelled}: true, {Running, Skipped}: true, {Running, Interrupted}: true,
		{Interrupted, Queued}: true, {Interrupted, Failed}: true,
	}
	// Check every pair, so adding a move without updating this test fails.
	for _, from := range all {
		for _, to := range all {
			if got := CanMove(from, to); got != allowed[[2]Run{from, to}] {
				t.Errorf("CanMove(%s, %s) = %v", from, to, got)
			}
		}
	}
}

func TestFinalStatesHaveNoWayOut(t *testing.T) {
	for _, from := range all {
		if !from.Final() {
			continue
		}
		for _, to := range all {
			if CanMove(from, to) {
				t.Errorf("final state %s can move to %s", from, to)
			}
		}
	}
}

func TestKnown(t *testing.T) {
	for _, s := range all {
		if !s.Known() {
			t.Errorf("%s should be known", s)
		}
	}
	if Run("lost").Known() {
		t.Error(`"lost" should not be known`)
	}
}
