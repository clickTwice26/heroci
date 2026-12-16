package github

import (
	"encoding/json"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// PullRequest is the part of a pull_request event heroci needs.
type PullRequest struct {
	Action string `json:"action"` // "opened", "synchronize", "closed", ...
	Number int    `json:"number"`
	PR     struct {
		Head struct {
			Ref  string `json:"ref"`
			SHA  string `json:"sha"`
			Repo *struct {
				FullName string `json:"full_name"`
			} `json:"repo"` // null when the fork was deleted
		} `json:"head"`
		Base struct {
			Ref string `json:"ref"`
		} `json:"base"`
	} `json:"pull_request"`
	Repo struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

// ParsePullRequest reads a pull_request event body.
func ParsePullRequest(body []byte) (PullRequest, error) {
	var p PullRequest
	if err := json.Unmarshal(body, &p); err != nil {
		return p, errcode.Wrap(errcode.WebhookPayload, err, "invalid pull_request event")
	}
	if p.Repo.FullName == "" || p.Number == 0 || p.PR.Head.SHA == "" || p.PR.Base.Ref == "" {
		return p, errcode.New(errcode.WebhookPayload, "pull_request event without repository, number, head or base")
	}
	return p, nil
}

// NewCode reports whether the event brings code to build: the pull
// request was opened, reopened, or got new commits.
func (p PullRequest) NewCode() bool {
	return p.Action == "opened" || p.Action == "synchronize" || p.Action == "reopened"
}

// FromFork reports whether the head branch lives in another repository.
// Its code comes from someone who cannot push to this one.
func (p PullRequest) FromFork() bool {
	return p.PR.Head.Repo == nil || p.PR.Head.Repo.FullName != p.Repo.FullName
}
