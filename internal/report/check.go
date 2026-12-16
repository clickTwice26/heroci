package report

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/github"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

// CheckName is the name heroci's check runs have on GitHub. Branch
// protection rules refer to it.
const CheckName = "heroci"

// logTailLines is how much of a failed run's log the check shows.
const logTailLines = 40

// maxSummary stays under GitHub's limit of 65535 characters.
const maxSummary = 60000

// checkFor builds the check run that shows run. logPath is the log of its
// latest attempt; workDir is where it was checked out, to make paths in
// annotations relative.
func checkFor(run store.Run, logPath, workDir string) github.Check {
	c := github.Check{Name: CheckName, HeadSHA: run.SHA, ExternalID: fmt.Sprint(run.ID)}
	switch run.State {
	case state.Queued:
		c.Status = github.CheckQueued
		c.Output = &github.CheckOutput{Title: "Queued", Summary: fmt.Sprintf("Run %d is waiting for a worker.", run.ID)}
		return c
	case state.Running, state.Interrupted:
		c.Status = github.CheckInProgress
		title := "Running"
		if run.State == state.Interrupted {
			title = "Interrupted: the server restarted, the run will be retried"
		}
		c.Output = &github.CheckOutput{Title: title, Summary: fmt.Sprintf("Run %d, attempt %d. Follow it with `hero logs -f %d`.", run.ID, run.Attempt, run.ID)}
		return c
	}

	c.Status = github.CheckCompleted
	c.Conclusion, c.Output = finished(run)
	if run.State == state.Failed {
		c.Output.Summary += failureDetails(logPath, workDir, c.Output)
	}
	return c
}

func finished(run store.Run) (string, *github.CheckOutput) {
	took := ""
	if run.StartedAt > 0 && run.FinishedAt >= run.StartedAt {
		took = " in " + time.Duration((run.FinishedAt-run.StartedAt)*int64(time.Millisecond)).Round(time.Second).String()
	}
	summary := fmt.Sprintf("Run %d (attempt %d) %s%s.", run.ID, run.Attempt, run.State, took)
	if run.Error != "" {
		summary += "\n\n" + run.Error
	}
	switch run.State {
	case state.Success:
		return github.ConclusionSuccess, &github.CheckOutput{Title: "Passed" + took, Summary: summary}
	case state.Cancelled:
		return github.ConclusionCancelled, &github.CheckOutput{Title: "Cancelled", Summary: summary}
	case state.Skipped:
		return github.ConclusionSkipped, &github.CheckOutput{Title: "Skipped: " + firstLine(run.Error), Summary: summary}
	default:
		return github.ConclusionFailure, &github.CheckOutput{Title: "Failed: " + firstLine(run.Error), Summary: summary}
	}
}

// failureDetails adds annotations to out and returns the end of the log,
// as markdown, to append to the summary.
func failureDetails(logPath, workDir string, out *github.CheckOutput) string {
	if logPath == "" {
		return ""
	}
	data, err := os.ReadFile(logPath) //nolint:gosec // built by worker.LogPath from numeric IDs
	if err != nil {
		return ""
	}
	out.Annotations = github.Annotations(bytes.NewReader(data), workDir)

	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	tail := strings.Join(lines[max(0, len(lines)-logTailLines):], "\n")
	tail = strings.ReplaceAll(tail, "```", "'''") // keep the code block closed
	const head = "\n\n**End of the log** (`hero logs` shows all of it):\n\n```\n"
	if room := maxSummary - len(out.Summary) - len(head) - 10; len(tail) > room {
		tail = tail[len(tail)-max(room, 0):] // keep the newest lines
	}
	return head + tail + "\n```\n"
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	if len(line) > 120 {
		line = line[:117] + "..."
	}
	return line
}
