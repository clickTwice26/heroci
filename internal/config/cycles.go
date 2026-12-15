package config

import (
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// checkCycles reports jobs whose `needs:` form a loop, such as a → b → a.
// Jobs in a loop could never start, so this is an error.
//
// It is a depth-first search: a job is "visiting" while we walk its needs.
// Reaching a job that is still "visiting" means we went around a loop.
func (c *checker) checkCycles(f *File) {
	const (
		unvisited = iota
		visiting
		done
	)
	state := map[string]int{}
	var stack []string

	var visit func(job string)
	visit = func(job string) {
		state[job] = visiting
		stack = append(stack, job)
		for _, need := range sortedNeeds(f, job) {
			switch state[need] {
			case unvisited:
				visit(need)
			case visiting:
				loop := append(slices.Clone(stack[slices.Index(stack, need):]), need)
				c.add(errcode.DependencyCycle, []string{"jobs", need, "needs"},
					"jobs depend on each other in a cycle: %s", strings.Join(loop, " → "))
			}
		}
		stack = stack[:len(stack)-1]
		state[job] = done
	}

	for _, job := range JobNames(f) {
		if state[job] == unvisited {
			visit(job)
		}
	}
}

// sortedNeeds returns the existing jobs that job needs, sorted, ignoring
// itself and unknown names (those are reported by checkNeeds).
func sortedNeeds(f *File, job string) []string {
	if f.Jobs[job] == nil {
		return nil
	}
	var needs []string
	for _, need := range f.Jobs[job].Needs {
		if need != job && hasKey(f.Jobs, need) {
			needs = append(needs, need)
		}
	}
	slices.Sort(needs)
	return slices.Compact(needs)
}
