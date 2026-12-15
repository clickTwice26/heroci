// Package state defines the life cycle of a run as an explicit state
// machine: the states, and which moves between them are allowed.
//
// It is pure data and functions, with no database and no I/O, so the rules
// are easy to read and to test. Package store refuses any change that is not
// allowed here, so an illegal state can never be written.
//
//	queued ──▶ running ──▶ success | failed | cancelled | skipped
//	  │           │
//	  │           └──▶ interrupted ──▶ queued (retry) | failed (gave up)
//	  └──▶ cancelled
//
// "interrupted" means heroci itself stopped while the run was going (crash,
// kill -9, power loss). Recovery decides whether to run it again.
// "skipped" means the commit's hero.yml does not ask to run for this event.
package state

import "slices"

// Run is the state of a run.
type Run string

// Run states.
const (
	Queued      Run = "queued"
	Running     Run = "running"
	Interrupted Run = "interrupted"
	Success     Run = "success"
	Failed      Run = "failed"
	Cancelled   Run = "cancelled"
	Skipped     Run = "skipped"
)

// moves lists, for each state, the states a run may move to next.
var moves = map[Run][]Run{
	Queued:      {Running, Cancelled},
	Running:     {Success, Failed, Cancelled, Skipped, Interrupted},
	Interrupted: {Queued, Failed},
}

// CanMove reports whether a run may move from one state to another.
func CanMove(from, to Run) bool {
	return slices.Contains(moves[from], to)
}

// Final reports whether a run in state s is finished for good.
func (s Run) Final() bool {
	return s == Success || s == Failed || s == Cancelled || s == Skipped
}

// Known reports whether s is one of the states above.
func (s Run) Known() bool {
	switch s {
	case Queued, Running, Interrupted, Success, Failed, Cancelled, Skipped:
		return true
	}
	return false
}
