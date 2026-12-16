package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/store"
)

// parseRunID reads the run number argument; "42" and "#42" both work.
func parseRunID(args []string) (int64, error) {
	if len(args) != 1 {
		return 0, errcode.New(errcode.Usage, "give one run number, for example: 42")
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(args[0], "#"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errcode.New(errcode.Usage, "%q is not a run number", args[0])
	}
	return id, nil
}

func shortSHA(sha string) string { return sha[:min(7, len(sha))] }

// ago says how long ago a time (Unix milliseconds) was, coarsely.
func ago(ms int64, now time.Time) string {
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

// took is how long a run has been running, or ran.
func took(r store.Run, now time.Time) string {
	if r.StartedAt == 0 {
		return "-"
	}
	end := now
	if r.FinishedAt != 0 {
		end = time.UnixMilli(r.FinishedAt)
	}
	return end.Sub(time.UnixMilli(r.StartedAt)).Round(time.Second).String()
}

func clock(ms int64) string {
	return time.UnixMilli(ms).Format("2006-01-02 15:04:05")
}
