package pipeline

import (
	"fmt"
	"path"

	"github.com/clickTwice26/heroci/internal/config"
)

// Events a run can be started by.
const (
	EventManual      = "manual" // hero run, or a person asking the server
	EventPush        = "push"
	EventPullRequest = "pull_request"
	EventSchedule    = "schedule" // queued by the server's scheduler, for on.schedule
	EventTag         = "tag"      // a tag pushed; the run's ref is the tag's name
	EventAfter       = "after"    // queued by the server for on.after
)

// Triggered reports whether f asks to run for event on branch. When it
// does not, reason says why, for the run's record.
//
// Manual runs always run. A push runs only when hero.yml has `on.push`
// and the branch matches one of its patterns (or it lists none). A pull
// request runs when hero.yml has `on.pull_request` and the branch it
// merges into, base, matches, as on GitHub. A tag runs when its name,
// given as branch, matches one of `on.tag`.
// Patterns use shell globs: "release/*" matches "release/1.2".
func Triggered(f *config.File, event, branch, base string) (ok bool, reason string) {
	switch event {
	case EventManual:
		return true, ""
	case EventPush:
		return branchMatches(f.On.Push, branch, "on.push")
	case EventPullRequest:
		return branchMatches(f.On.PullRequest, base, "on.pull_request")
	case EventAfter:
		if len(f.On.After) == 0 {
			return false, "hero.yml has no `on.after` any more"
		}
		return true, ""
	case EventTag:
		for _, pattern := range f.On.Tag {
			if matched, err := path.Match(pattern, branch); err == nil && matched {
				return true, ""
			}
		}
		if len(f.On.Tag) == 0 {
			return false, "hero.yml has no `on.tag`"
		}
		return false, fmt.Sprintf("tag %q does not match on.tag %v", branch, f.On.Tag)
	case EventSchedule:
		if len(f.On.Schedule) == 0 {
			return false, "hero.yml has no `on.schedule` any more"
		}
		return true, ""
	default:
		return false, fmt.Sprintf("hero.yml does not handle %q events yet", event)
	}
}

func branchMatches(filter *config.BranchFilter, branch, key string) (bool, string) {
	if filter == nil {
		return false, fmt.Sprintf("hero.yml has no `%s`", key)
	}
	if len(filter.Branches) == 0 {
		return true, ""
	}
	for _, pattern := range filter.Branches {
		if matched, err := path.Match(pattern, branch); err == nil && matched {
			return true, ""
		}
	}
	return false, fmt.Sprintf("branch %q does not match %s.branches %v", branch, key, filter.Branches)
}
