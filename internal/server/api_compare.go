package server

import (
	"context"
	"slices"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/github"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

// CompareParams is the parameter of "runs.compare".
type CompareParams struct {
	Repo  string `json:"repo"`
	Limit int    `json:"limit,omitempty"` // commits; default 10, at most 50
}

// Comparison is one commit's result on both sides.
type Comparison struct {
	SHA    string        `json:"sha"`
	Ref    string        `json:"ref"`
	Event  string        `json:"event"`
	Hero   store.Run     `json:"hero"`   // heroci's latest run of the commit
	GitHub ActionsResult `json:"github"` // GitHub Actions on the same commit
	// Agree is "yes" or "no" once both sides have finished, "" until then.
	Agree string `json:"agree"`
}

// ActionsResult sums up GitHub Actions' check runs on a commit.
type ActionsResult struct {
	State   string   `json:"state"` // success, failure, pending, or none (no GitHub Actions run)
	Jobs    int      `json:"jobs"`
	Failed  []string `json:"failed,omitempty"` // names of the jobs that did not succeed
	Seconds int64    `json:"seconds,omitempty"`
	Error   string   `json:"error,omitempty"` // GitHub could not be asked
}

// compare lists a repository's recent commits with heroci's result next to
// GitHub Actions', for trying heroci in shadow mode before switching.
func (a *api) compare(ctx context.Context, p CompareParams) ([]Comparison, error) {
	if _, ok := a.cfg.Repos[p.Repo]; !ok {
		return nil, errcode.New(errcode.ServerConfig, "repository %q is not in server.yml", p.Repo)
	}
	gh := a.cfg.API()
	if gh == nil {
		return nil, errcode.New(errcode.ServerConfig, "hero compare reads GitHub Actions' results through the github section of server.yml, which is not set")
	}
	limit := p.Limit
	if limit <= 0 {
		limit = 10
	}
	limit = min(limit, 50)
	// A commit can have several runs (a push and a pull request, reruns):
	// read more runs than commits, and keep the newest run of each.
	runs, err := a.db.ListRuns(ctx, store.RunFilter{Repo: p.Repo, Limit: limit * 4})
	if err != nil {
		return nil, err
	}
	out := []Comparison{}
	seen := map[string]bool{}
	for _, run := range runs {
		if seen[run.SHA] || len(out) == limit {
			continue
		}
		seen[run.SHA] = true
		c := Comparison{SHA: run.SHA, Ref: run.Ref, Event: run.Event, Hero: run}
		checks, err := gh.CommitChecks(ctx, p.Repo, run.SHA, github.ActionsApp)
		if err != nil {
			c.GitHub = ActionsResult{State: "unknown", Error: err.Error()}
		} else {
			c.GitHub = summarize(checks)
		}
		c.Agree = agree(run.State, c.GitHub.State)
		out = append(out, c)
	}
	return out, nil
}

// summarize turns a commit's check runs into one result: pending while
// any runs, failure if any job did not succeed (skipped and neutral jobs
// count as success, as on GitHub), success otherwise.
func summarize(checks []github.CheckResult) ActionsResult {
	r := ActionsResult{State: "none", Jobs: len(checks)}
	if len(checks) == 0 {
		return r
	}
	r.State = "success"
	var first, last time.Time
	for _, c := range checks {
		switch {
		case c.Status != github.CheckCompleted:
			r.State = "pending"
		case c.Conclusion != github.ConclusionSuccess && c.Conclusion != github.ConclusionSkipped && c.Conclusion != "neutral":
			r.Failed = append(r.Failed, c.Name)
		}
		if !c.StartedAt.IsZero() && (first.IsZero() || c.StartedAt.Before(first)) {
			first = c.StartedAt
		}
		if c.CompletedAt.After(last) {
			last = c.CompletedAt
		}
	}
	slices.Sort(r.Failed)
	if r.State != "pending" {
		if len(r.Failed) > 0 {
			r.State = "failure"
		}
		if !first.IsZero() && last.After(first) {
			r.Seconds = int64(last.Sub(first).Seconds())
		}
	}
	return r
}

// agree compares the two sides once both have finished.
func agree(hero state.Run, actions string) string {
	heroDone := hero == state.Success || hero == state.Failed
	if !heroDone || (actions != "success" && actions != "failure") {
		return ""
	}
	if (hero == state.Success) == (actions == "success") {
		return "yes"
	}
	return "no"
}
