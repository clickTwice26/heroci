package migrate

import (
	"maps"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
)

// workflowTriggers converts one workflow's on:.
func (c *converter) workflowTriggers(w *Workflow) config.Triggers {
	var t config.Triggers
	for _, name := range w.On.Order {
		ev := w.On.ByName[name]
		where := w.File + " on." + name
		switch name {
		case "push":
			t.Push = c.pushFilter(where, ev)
			if len(ev.Tags) > 0 {
				t.Tag = ev.Tags
				c.add(Manual, where+".tags", "written to on.tag", "this heroci version reads on.tag but does not start runs for tags yet", docTriggers)
			}
		case "pull_request":
			t.PullRequest = c.branchFilter(where, ev)
			if len(ev.Types) > 0 {
				c.add(Mapped, where+".types", "not kept", "heroci runs pull requests when they are opened or get new commits", docTriggers)
			}
		case "schedule":
			t.Schedule = append(t.Schedule, ev.Crons...)
			c.add(Converted, where, strings.Join(ev.Crons, ", "), "GitHub and heroci both read the times as UTC", "")
		case "workflow_dispatch":
			t.Manual = c.manual(where, ev)
		case "pull_request_target":
			c.add(Manual, where, "not converted", "heroci runs pull requests in their own checkout and refuses forks; use pull_request", docTriggers)
		default:
			c.add(Manual, where, "not converted", "heroci has no "+name+" trigger; `hero run --remote` starts a run by hand", docTriggers)
		}
		c.unknownKeys(where, ev.Keys, "branches", "branches-ignore", "tags", "tags-ignore", "paths", "paths-ignore", "types", "inputs")
	}
	return t
}

// pushFilter converts on.push. A push filter with tags but no branches
// runs only for tags on GitHub, so it has no branch trigger.
func (c *converter) pushFilter(where string, ev *Event) *config.BranchFilter {
	if (len(ev.Tags) > 0 || len(ev.TagsIgnore) > 0) && len(ev.Branches) == 0 && len(ev.BranchesIgnore) == 0 {
		return nil
	}
	if len(ev.TagsIgnore) > 0 {
		c.add(Manual, where+".tags-ignore", "not converted", "heroci has no tag filters to ignore", docTriggers)
	}
	return c.branchFilter(where, ev)
}

func (c *converter) branchFilter(where string, ev *Event) *config.BranchFilter {
	f := &config.BranchFilter{Branches: ev.Branches, Paths: ev.Paths}
	c.add(Converted, where, describeFilter(f), "", "")
	if len(ev.Paths) > 0 {
		c.add(Manual, where+".paths", "written to paths", "this heroci version reads paths but still runs for every change", docTriggers)
	}
	if len(ev.BranchesIgnore) > 0 || len(ev.PathsIgnore) > 0 {
		c.add(Manual, where, "branches-ignore and paths-ignore not converted",
			"heroci filters only by what to include, so this now runs for the ignored branches or paths too", docTriggers)
	}
	return f
}

func describeFilter(f *config.BranchFilter) string {
	if len(f.Branches) == 0 {
		return "every branch"
	}
	return "branches " + strings.Join(f.Branches, ", ")
}

// manual converts workflow_dispatch and its inputs.
func (c *converter) manual(where string, ev *Event) *config.Manual {
	m := &config.Manual{}
	for _, name := range slices.Sorted(maps.Keys(ev.Inputs)) {
		in := ev.Inputs[name]
		out := &config.Input{Description: in.Description, Default: in.Default, Required: in.Required == "true", Options: in.Options}
		switch in.Type {
		case "boolean":
			out.Options = []string{"true", "false"}
		case "environment":
			c.add(Mapped, where+".inputs."+name, "a plain text input", "heroci has no environment inputs", docTriggers)
		}
		if m.Inputs == nil {
			m.Inputs = map[string]*config.Input{}
		}
		m.Inputs[name] = out
	}
	c.add(Converted, where, "on.manual, for `hero run --remote`", "", "")
	return m
}

func appendNew(list []string, more ...string) []string {
	for _, s := range more {
		if !slices.Contains(list, s) {
			list = append(list, s)
		}
	}
	return list
}
