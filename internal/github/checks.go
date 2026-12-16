package github

import (
	"context"
	"net/http"
	"strconv"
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
