// Package view words what heroci knows about runs and environments, so the
// CLI and the dashboard say it the same way.
package view

import (
	"fmt"
	"time"

	"github.com/clickTwice26/heroci/internal/store"
)

// ShortSHA is the short form of a commit ID.
func ShortSHA(sha string) string { return sha[:min(7, len(sha))] }

// Ago says how long ago a time (Unix milliseconds) was, coarsely.
func Ago(ms int64, now time.Time) string {
	if ms == 0 {
		return "-"
	}
	d := now.Sub(time.UnixMilli(ms))
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

// Took is how long a run has been running, or ran.
func Took(r store.Run, now time.Time) string {
	if r.StartedAt == 0 {
		return "-"
	}
	end := now
	if r.FinishedAt != 0 {
		end = time.UnixMilli(r.FinishedAt)
	}
	return end.Sub(time.UnixMilli(r.StartedAt)).Round(time.Second).String()
}

// EnvStatus says whether an environment is fine, or why not.
func EnvStatus(e store.Environment) string {
	switch {
	case e.Frozen:
		return "frozen: " + e.FrozenReason
	case e.CurrentRelease != "" && e.CurrentRelease != e.LastGoodRelease:
		return "LIVE RELEASE FAILED ITS HEALTH CHECK"
	case e.FailuresInRow > 0:
		return fmt.Sprintf("%d failed deploy(s) in a row", e.FailuresInRow)
	}
	return "ok"
}
