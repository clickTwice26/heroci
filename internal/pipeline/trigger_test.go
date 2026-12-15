package pipeline

import (
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
)

func TestTriggered(t *testing.T) {
	withBranches := &config.File{On: config.Triggers{Push: &config.BranchFilter{Branches: []string{"main", "release/*"}}}}
	anyBranch := &config.File{On: config.Triggers{Push: &config.BranchFilter{}}}
	noPush := &config.File{}

	tests := []struct {
		name   string
		file   *config.File
		event  string
		branch string
		want   bool
	}{
		{"manual always runs", noPush, EventManual, "", true},
		{"push to listed branch", withBranches, EventPush, "main", true},
		{"push matches glob", withBranches, EventPush, "release/1.2", true},
		{"glob does not cross slashes", withBranches, EventPush, "release/1/2", false},
		{"push to other branch", withBranches, EventPush, "dev", false},
		{"no branch list means any", anyBranch, EventPush, "dev", true},
		{"no on.push", noPush, EventPush, "main", false},
		{"unknown event", anyBranch, "release", "main", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := Triggered(tt.file, tt.event, tt.branch)
			if got != tt.want {
				t.Errorf("Triggered = %v (%s), want %v", got, reason, tt.want)
			}
			if !got && reason == "" {
				t.Error("a run that is not triggered needs a reason")
			}
		})
	}
}
