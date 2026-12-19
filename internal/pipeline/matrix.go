package pipeline

import (
	"maps"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
)

// Combination is one entry of an expanded matrix, e.g. {"go": "1.26", "os": "linux"}.
type Combination map[string]string

// Expand returns the combinations of a matrix, as GitHub Actions does.
//
// First every combination of the values, in a stable order: keys sorted
// by name, values in the order they were written. An empty matrix has
// exactly one, empty, combination.
//
//	{go: [1.26, 1.27], os: [linux]}  →  {go=1.26 os=linux}, {go=1.27 os=linux}
//
// Then exclude drops each combination that has all of an entry's values.
// Then each include entry is added to every combination it does not
// contradict: it may add keys, and change keys an earlier include added,
// but not the matrix's own values. An entry that fits no combination
// becomes a combination of its own.
func Expand(m config.Matrix) []Combination {
	combos := []Combination{{}}
	if len(m.Values) == 0 && len(m.Include) > 0 {
		combos = nil // only include: each entry is a combination
	}
	for _, key := range slices.Sorted(maps.Keys(m.Values)) {
		var next []Combination
		for _, combo := range combos {
			for _, value := range m.Values[key] {
				c := maps.Clone(combo)
				c[key] = value
				next = append(next, c)
			}
		}
		combos = next
	}
	combos = slices.DeleteFunc(combos, func(c Combination) bool {
		return slices.ContainsFunc(m.Exclude, func(entry map[string]string) bool { return has(c, entry) })
	})
	original := len(combos)
	for _, entry := range m.Include {
		fits := false
		for _, c := range combos[:original] {
			if contradicts(c, entry, m.Values) {
				continue
			}
			fits = true
			maps.Copy(c, entry)
		}
		if !fits && !slices.ContainsFunc(combos, func(c Combination) bool { return maps.Equal(c, entry) }) {
			combos = append(combos, maps.Clone(Combination(entry)))
		}
	}
	return combos
}

// has reports whether c has every value of entry.
func has(c Combination, entry map[string]string) bool {
	for key, value := range entry {
		if v, ok := c[key]; !ok || v != value {
			return false
		}
	}
	return true
}

// contradicts reports whether entry would change one of the matrix's own
// values in c.
func contradicts(c Combination, entry map[string]string, values map[string][]string) bool {
	for key, value := range entry {
		if _, own := values[key]; own && c[key] != value {
			return true
		}
	}
	return false
}

// Label is a short, readable form used in job IDs: "go=1.26,os=linux".
func (c Combination) Label() string {
	parts := make([]string, 0, len(c))
	for _, key := range slices.Sorted(maps.Keys(c)) {
		parts = append(parts, key+"="+c[key])
	}
	return strings.Join(parts, ",")
}

// NeedOutputEnv is the environment variable an output of a needed job is
// given as: output "version" of job "build-image" is
// HERO_NEEDS_BUILD_IMAGE_VERSION.
func NeedOutputEnv(job, name string) string {
	up := func(s string) string { return strings.ToUpper(strings.ReplaceAll(s, "-", "_")) }
	return "HERO_NEEDS_" + up(job) + "_" + up(name)
}

// GitHubEvent is GitHub's name for a heroci event, as actions and ID
// tokens use it.
func GitHubEvent(event string) string {
	switch event {
	case EventTag:
		return "push"
	case EventManual:
		return "workflow_dispatch"
	case EventAfter:
		return "workflow_run"
	}
	return event
}

// StepOutputEnv is the environment variable later steps of a job read
// an action step's output from: step "node" and output "cache-hit" give
// HERO_STEPS_NODE_CACHE_HIT.
func StepOutputEnv(step, name string) string {
	up := func(s string) string {
		return strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z':
				return r - 'a' + 'A'
			case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
				return r
			}
			return '_'
		}, s)
	}
	return "HERO_STEPS_" + up(step) + "_" + up(name)
}

// EnvName is the environment variable a matrix key is exposed as:
// "go-version" becomes "HERO_MATRIX_GO_VERSION".
func EnvName(key string) string {
	return "HERO_MATRIX_" + strings.ToUpper(strings.ReplaceAll(key, "-", "_"))
}
