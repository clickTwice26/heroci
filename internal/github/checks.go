package github

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Check run statuses and conclusions, as GitHub names them.
const (
	CheckQueued     = "queued"
	CheckInProgress = "in_progress"
	CheckCompleted  = "completed"

	ConclusionSuccess   = "success"
	ConclusionFailure   = "failure"
	ConclusionCancelled = "cancelled"
	ConclusionSkipped   = "skipped"
	ConclusionTimedOut  = "timed_out"
)

// MaxAnnotations is how many annotations GitHub takes in one request.
const MaxAnnotations = 50

// Check is a check run: one line in a pull request's checks list.
type Check struct {
	Name       string       `json:"name"`
	HeadSHA    string       `json:"head_sha,omitempty"`
	ExternalID string       `json:"external_id,omitempty"` // heroci's run ID
	DetailsURL string       `json:"details_url,omitempty"`
	Status     string       `json:"status"`
	Conclusion string       `json:"conclusion,omitempty"` // set when Status is completed
	Output     *CheckOutput `json:"output,omitempty"`
}

// CheckOutput is what GitHub shows when the check is opened.
type CheckOutput struct {
	Title       string       `json:"title"`
	Summary     string       `json:"summary"` // markdown, at most 65535 characters
	Annotations []Annotation `json:"annotations,omitempty"`
}

// Annotation marks a line of a file, like a compiler error.
type Annotation struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Level     string `json:"annotation_level"` // notice, warning or failure
	Message   string `json:"message"`
}

// CreateCheck creates a check run and returns its ID.
func (api *API) CreateCheck(ctx context.Context, repo string, c Check) (int64, error) {
	var created struct {
		ID int64 `json:"id"`
	}
	err := api.call(ctx, repo, http.MethodPost, "/repos/"+repo+"/check-runs", c, &created)
	return created.ID, err
}

// UpdateCheck replaces a check run's status and output.
func (api *API) UpdateCheck(ctx context.Context, repo string, id int64, c Check) error {
	c.HeadSHA = "" // fixed at creation
	return api.call(ctx, repo, http.MethodPatch, "/repos/"+repo+"/check-runs/"+strconv.FormatInt(id, 10), c, nil)
}

// ActionsApp is the slug of the GitHub app that posts GitHub Actions
// jobs as check runs.
const ActionsApp = "github-actions"

// CheckResult is a check run as read back from GitHub.
type CheckResult struct {
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Conclusion  string    `json:"conclusion"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"`
	App         string    `json:"app"` // the slug of the app that made it
}

// CommitChecks returns the latest check runs on a commit made by app
// (such as ActionsApp), at most 100: GitHub's largest page, and far more
// jobs than one commit has.
func (api *API) CommitChecks(ctx context.Context, repo, sha, app string) ([]CheckResult, error) {
	var page struct {
		CheckRuns []struct {
			CheckResult
			App struct {
				Slug string `json:"slug"`
			} `json:"app"`
		} `json:"check_runs"`
	}
	path := "/repos/" + repo + "/commits/" + url.PathEscape(sha) + "/check-runs?filter=latest&per_page=100"
	if err := api.call(ctx, repo, http.MethodGet, path, nil, &page); err != nil {
		return nil, err
	}
	var out []CheckResult
	for _, c := range page.CheckRuns {
		if c.App.Slug == app {
			c.CheckResult.App = c.App.Slug
			out = append(out, c.CheckResult)
		}
	}
	return out, nil
}
