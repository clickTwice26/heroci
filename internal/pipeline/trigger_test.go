package pipeline

import (
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
)

func TestTriggered(t *testing.T) {
	withBranches := &config.File{On: config.Triggers{Push: &config.BranchFilter{Branches: []string{"main", "release/*"}}}}
	anyBranch := &config.File{On: config.Triggers{Push: &config.BranchFilter{}}}
	noPush := &config.File{}
	prToMain := &config.File{On: config.Triggers{PullRequest: &config.BranchFilter{Branches: []string{"main"}}}}

	tests := []struct {
		name   string
		file   *config.File
		event  string
		branch string
		base   string
		want   bool
	}{
		{"manual always runs", noPush, EventManual, "", "", true},
		{"push to listed branch", withBranches, EventPush, "main", "", true},
		{"push matches glob", withBranches, EventPush, "release/1.2", "", true},
		{"glob does not cross slashes", withBranches, EventPush, "release/1/2", "", false},
		{"push to other branch", withBranches, EventPush, "dev", "", false},
		{"no branch list means any", anyBranch, EventPush, "dev", "", true},
		{"no on.push", noPush, EventPush, "main", "", false},
		{"unknown event", anyBranch, "release", "main", "", false},
		{"pull request into a listed base", prToMain, EventPullRequest, "feature", "main", true},
		{"pull request into another base", prToMain, EventPullRequest, "feature", "dev", false},
		{"no on.pull_request", anyBranch, EventPullRequest, "main", "main", false},
		{"schedule", &config.File{On: config.Triggers{Schedule: []string{"@daily"}}}, EventSchedule, "main", "", true},
		{"tag matches", &config.File{On: config.Triggers{Tag: []string{"v*"}}}, EventTag, "v1.2.0", "", true},
		{"tag does not match", &config.File{On: config.Triggers{Tag: []string{"v*"}}}, EventTag, "nightly", "", false},
		{"no on.tag", anyBranch, EventTag, "v1", "", false},
		{"after", &config.File{On: config.Triggers{After: []*config.After{{Repo: "acme/lib"}}}}, EventAfter, "main", "", true},
		{"after removed since", anyBranch, EventAfter, "main", "", false},
		{"schedule removed since", anyBranch, EventSchedule, "main", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := Triggered(tt.file, tt.event, tt.branch, tt.base)
			if got != tt.want {
				t.Errorf("Triggered = %v (%s), want %v", got, reason, tt.want)
			}
			if !got && reason == "" {
				t.Error("a run that is not triggered needs a reason")
			}
		})
	}
}
