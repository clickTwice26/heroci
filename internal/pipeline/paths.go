package pipeline

import (
	"fmt"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/glob"
)

// PathsMatch reports whether a change to files should start a run under
// filter's `paths:`. With no paths, every change does. Otherwise a run
// starts if at least one changed file is selected, as on GitHub: the
// patterns are read in order, a file matching a pattern is selected, and
// a later pattern starting with "!" unselects it again.
//
//	paths: ["src/**", "!src/**/*.md"]   # code under src, but not its docs
//	paths: ["**", "!docs/**"]           # everything except docs
//
// When reason is not empty, it says why the run does not start.
func PathsMatch(filter *config.BranchFilter, key string, changed []string) (ok bool, reason string) {
	if filter == nil || len(filter.Paths) == 0 {
		return true, ""
	}
	for _, file := range changed {
		if selected(filter.Paths, file) {
			return true, ""
		}
	}
	if len(changed) == 0 {
		return false, fmt.Sprintf("no files changed, and %s.paths is set", key)
	}
	return false, fmt.Sprintf("none of the %d changed file(s) match %s.paths %v", len(changed), key, filter.Paths)
}

func selected(patterns []string, file string) bool {
	in := false
	for _, p := range patterns {
		pattern, negated := strings.CutPrefix(p, "!")
		if glob.Match(pattern, file) {
			in = !negated
		}
	}
	return in
}
