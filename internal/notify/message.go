package notify

import (
	"fmt"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/store"
)

// maxDetail keeps messages readable, and under every service's limit.
const maxDetail = 500

// kindTest is the event of TestEvent; it is never stored.
const kindTest = "test"

// TestEvent is a message for trying a channel out.
func TestEvent(now time.Time) store.Event {
	return store.Event{Kind: kindTest, At: now.UnixMilli()}
}

// title says what happened, in one line.
func title(e store.Event) string {
	if e.Kind == kindTest {
		return "heroci: test message"
	}
	run := fmt.Sprintf("run %d", e.Run.ID)
	var what string
	switch e.Kind {
	case store.EventRunFailed:
		what = run + " failed"
	case store.EventRunRecovered:
		what = run + " passed again"
	case store.EventDeploySucceeded:
		what = "deployed to " + e.Env
	case store.EventDeployFailed:
		what = "deploy to " + e.Env + " failed"
	case store.EventDeployRolledBack:
		what = "deploy to " + e.Env + " was rolled back"
	case store.EventDeploySkipped:
		what = "deploy to " + e.Env + " was skipped"
	case store.EventApprovalWaiting:
		what = "deploy to " + e.Env + " waits for your approval"
	default:
		what = run + ": " + e.Kind
	}
	return oneLine(e.Run.Repo + ": " + what)
}

// body says which commit, why, and what to do next.
func body(e store.Event) string {
	if e.Kind == kindTest {
		return "This channel works."
	}
	sha := e.Run.SHA[:min(7, len(e.Run.SHA))]
	lines := []string{oneLine(fmt.Sprintf("%s at %s, run %d", e.Run.Ref, sha, e.Run.ID))}
	if e.Detail != "" {
		lines = append(lines, truncate(e.Detail, maxDetail))
	}
	switch e.Kind {
	case store.EventApprovalWaiting:
		lines = append(lines, fmt.Sprintf("Decide: hero approve %d --env %s, or hero reject %d --env %s", e.Run.ID, e.Env, e.Run.ID, e.Env))
	case store.EventRunFailed, store.EventDeployFailed, store.EventDeployRolledBack:
		lines = append(lines, fmt.Sprintf("Log: hero logs %d", e.Run.ID))
	}
	return strings.Join(lines, "\n")
}

func text(e store.Event) string { return title(e) + "\n" + body(e) }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// truncate cuts s to at most n characters.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
