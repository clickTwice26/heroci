package migrate

import (
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/cron"
	"github.com/clickTwice26/heroci/internal/glob"
)

// triggers sets the file's on: from every workflow. With one workflow, or
// several with the same triggers, that is all. Otherwise on: is the union
// of them, and each workflow gets a guard: an `if:` for its jobs that
// keeps them to the events of their own workflow.
func (c *converter) triggers(workflows []*Workflow) map[*Workflow]string {
	each := make([]config.Triggers, len(workflows))
	index := map[*Workflow]int{}
	for i, w := range workflows {
		each[i] = c.workflowTriggers(w)
		index[w] = i
	}
	// A follower runs on the events of the workflow it follows; a chain
	// (a → b → c) takes as many passes as it is long.
	own := slices.Clone(each)
	quiet := &converter{} // the passes before the last report nothing
	for pass := range workflows {
		reporter := quiet
		if pass == len(workflows)-1 {
			reporter = c
		}
		for _, w := range workflows {
			if target := c.after[w]; target != nil {
				ev := w.On.ByName["workflow_run"]
				each[index[w]] = reporter.followTriggers(w.File+" on.workflow_run", own[index[w]], each[index[target]], ev.Branches)
			}
		}
	}
	same := true
	for _, t := range each[1:] {
		same = same && reflect.DeepEqual(t, each[0])
	}
	c.file.On = each[0]
	if same {
		return nil
	}
	guards := map[*Workflow]string{}
	for i, w := range workflows[1:] {
		c.file.On = c.union(w.File, c.file.On, each[i+1])
	}
	for i, w := range workflows {
		guards[w] = c.guard(w.File, each[i], c.file.On)
	}
	return guards
}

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
				c.add(Converted, where+".tags", "on.tag: "+strings.Join(ev.Tags, ", "), "", "")
			}
		case "pull_request":
			t.PullRequest = c.branchFilter(where, ev)
			if len(ev.Types) > 0 {
				c.add(Mapped, where+".types", "not kept", "heroci runs pull requests when they are opened or get new commits", docTriggers)
			}
		case "schedule":
			t.Schedule = append(t.Schedule, c.crons(where, ev.Crons)...)
		case "workflow_dispatch":
			t.Manual = c.manual(where, ev)
		case "workflow_run":
			// See follows: the converter gives the workflow the other's triggers.
		case "pull_request_target":
			c.add(Manual, where, "not converted", "heroci runs pull requests in their own checkout and refuses forks; use pull_request", docTriggers)
		default:
			c.add(Manual, where, "not converted", "heroci has no "+name+" trigger; `hero run --remote` starts a run by hand", docTriggers)
		}
		c.unknownKeys(where, ev.Keys, "branches", "branches-ignore", "tags", "tags-ignore", "paths", "paths-ignore", "types", "inputs", "workflows")
	}
	return t
}

// crons keeps the schedules heroci can read. Both read them as UTC.
func (c *converter) crons(where string, crons []string) []string {
	var out []string
	for _, expr := range crons {
		if _, err := cron.Parse(expr); err != nil {
			c.add(Manual, where, fmt.Sprintf("%q not converted", expr), err.Error(), docTriggers)
			continue
		}
		out = append(out, expr)
		c.add(Converted, where, expr, "GitHub and heroci both read the times as UTC", "")
	}
	return out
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
	f := &config.BranchFilter{Branches: ev.Branches, Paths: c.pathPatterns(where, ev)}
	c.add(Converted, where, describeFilter(f), "", "")
	if len(ev.BranchesIgnore) > 0 {
		c.add(Manual, where, "branches-ignore not converted",
			"heroci filters branches only by what to include, so this now runs for the ignored branches too", docTriggers)
	}
	return f
}

// pathPatterns converts paths, or paths-ignore as "everything but":
// [**, !docs/**]. GitHub's "**.js" (any .js file) is "**/*.js" in heroci.
func (c *converter) pathPatterns(where string, ev *Event) []string {
	patterns := []string(ev.Paths)
	if len(ev.PathsIgnore) > 0 {
		if len(ev.Paths) > 0 {
			c.add(Manual, where+".paths-ignore", "not converted", "GitHub does not allow paths and paths-ignore together", docTriggers)
		} else {
			patterns = []string{"**"}
			for _, p := range ev.PathsIgnore {
				patterns = append(patterns, "!"+strings.TrimPrefix(p, "!"))
			}
		}
	}
	var out []string
	for _, p := range patterns {
		pattern, negated := strings.CutPrefix(p, "!")
		pattern = anyDepth.ReplaceAllString(pattern, "**/*$1")
		if err := glob.Valid(pattern); err != nil {
			c.add(Manual, where+".paths", fmt.Sprintf("%q not converted", p), err.Error(), docTriggers)
			continue
		}
		if negated {
			pattern = "!" + pattern
		}
		out = append(out, pattern)
	}
	if len(out) > 0 {
		c.add(Converted, where+".paths", strings.Join(out, ", "), "heroci runs only when a changed file matches", "")
	}
	return out
}

// anyDepth matches a pattern segment such as "**.js".
var anyDepth = regexp.MustCompile(`\*\*([^/*][^/]*)`)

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
		if in == nil {
			in = &Input{}
		}
		heroName := inputName(name)
		if !envName.MatchString(heroName) {
			c.add(Manual, where+".inputs."+name, "not converted", "heroci input names use letters, digits and '_', and do not start with a digit", docTriggers)
			continue
		}
		if heroName != name {
			c.add(Mapped, where+".inputs."+name, "renamed "+heroName, "heroci gives inputs to steps as $HERO_INPUT_<NAME>, so names cannot hold '-'", docTriggers)
		}
		out := &config.Input{Description: in.Description, Default: in.Default, Required: in.Required == "true", Options: in.Options}
		switch in.Type {
		case "boolean":
			out.Options = []string{"true", "false"}
			out.Default = strings.ToLower(out.Default)
		case "environment":
			c.add(Mapped, where+".inputs."+name, "a plain text input", "heroci has no environment inputs", docTriggers)
		}
		c.inputDefault(where+".inputs."+name, out)
		if m.Inputs == nil {
			m.Inputs = map[string]*config.Input{}
		}
		m.Inputs[heroName] = out
	}
	c.add(Converted, where, "on.manual, for `hero run --remote`", "", "")
	return m
}

// inputDefault keeps an input's default within heroci's rules: it must
// be one of the options, and a required input has none. On GitHub a
// required input with a default always has a value, so the default wins.
func (c *converter) inputDefault(where string, in *config.Input) {
	if in.Default != "" && len(in.Options) > 0 && !slices.Contains(in.Options, in.Default) {
		c.add(Manual, where+".default", "not converted", fmt.Sprintf("%q is not one of the options", in.Default), docTriggers)
		in.Default = ""
	}
	if in.Required && in.Default != "" {
		in.Required = false
		c.add(Mapped, where+".required", "not kept", "the input has a default, so it always has a value", docTriggers)
	}
}

// union merges the triggers of another workflow into t.
func (c *converter) union(file string, t, o config.Triggers) config.Triggers {
	t.Push = unionFilter(t.Push, o.Push)
	t.PullRequest = unionFilter(t.PullRequest, o.PullRequest)
	t.Tag = appendNew(t.Tag, o.Tag...)
	t.Schedule = appendNew(t.Schedule, o.Schedule...)
	switch {
	case t.Manual == nil:
		t.Manual = o.Manual
	case o.Manual != nil:
		for name, in := range o.Manual.Inputs {
			if _, taken := t.Manual.Inputs[name]; taken {
				c.add(Manual, file+" on.workflow_dispatch.inputs."+name, "not converted", "another workflow has an input of this name", docTriggers)
				continue
			}
			if t.Manual.Inputs == nil {
				t.Manual.Inputs = map[string]*config.Input{}
			}
			t.Manual.Inputs[name] = in
		}
	}
	return t
}

// unionFilter widens a filter to cover o too. No list means "any", so it
// wins over every list.
func unionFilter(a, b *config.BranchFilter) *config.BranchFilter {
	if a == nil || b == nil {
		if a == nil {
			return b
		}
		return a
	}
	out := &config.BranchFilter{}
	if len(a.Branches) > 0 && len(b.Branches) > 0 {
		out.Branches = appendNew(slices.Clone(a.Branches), b.Branches...)
	}
	// Paths with "!" do not add up: one list's exclusion would drop files
	// the other selects. Then every change runs, which is never too few.
	if len(a.Paths) > 0 && len(b.Paths) > 0 && !excludes(a.Paths) && !excludes(b.Paths) {
		out.Paths = appendNew(slices.Clone(a.Paths), b.Paths...)
	}
	return out
}

func excludes(patterns []string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return strings.HasPrefix(p, "!") })
}

func appendNew(list []string, more ...string) []string {
	for _, s := range more {
		if !slices.Contains(list, s) {
			list = append(list, s)
		}
	}
	return list
}

// guard is an `if:` true only for the events of one workflow, t, within
// the merged triggers all. Branch lists narrower than the merged ones
// are checked by name; patterns and paths cannot be, and are reported.
func (c *converter) guard(file string, t, all config.Triggers) string {
	var parts []string
	if t.Push != nil {
		parts = append(parts, c.eventGuard(file, "push", t.Push, all.Push))
	}
	if t.PullRequest != nil {
		part := "event == 'pull_request'"
		if !reflect.DeepEqual(t.PullRequest, all.PullRequest) {
			c.add(Manual, file+" on.pull_request", "jobs also run for pull requests of the other workflows",
				"heroci's conditions see the pull request's branch, not the branch it merges into", docTriggers)
		}
		parts = append(parts, part)
	}
	if len(t.Schedule) > 0 {
		parts = append(parts, "event == 'schedule'")
		if len(t.Schedule) != len(all.Schedule) {
			c.add(Manual, file+" on.schedule", "jobs run at the times of the other workflows too", "heroci's conditions cannot tell schedules apart", docTriggers)
		}
	}
	if t.Manual != nil {
		parts = append(parts, "event == 'manual'")
	}
	if len(t.Tag) > 0 {
		parts = append(parts, "event == 'tag'")
		if !slices.Equal(t.Tag, all.Tag) {
			c.add(Manual, file+" on.push.tags", "jobs also run for the tags of the other workflows",
				"heroci's conditions can compare a tag's name, but not match it with a pattern", docTriggers)
		}
	}
	if len(parts) == 0 {
		c.add(Manual, file, "jobs disabled with if: false", "it has no trigger heroci runs", docTriggers)
		return "false"
	}
	return strings.Join(parts, " || ")
}

func (c *converter) eventGuard(file, event string, mine, all *config.BranchFilter) string {
	part := "event == '" + event + "'"
	if len(mine.Branches) == 0 || reflect.DeepEqual(mine.Branches, all.Branches) {
		return part
	}
	var names []string
	for _, b := range mine.Branches {
		if strings.ContainsAny(b, "*?[!") {
			c.add(Manual, file+" on."+event, "jobs also run for the branches of the other workflows",
				"the branch pattern "+b+" cannot be checked in a condition", docTriggers)
			return part
		}
		names = append(names, "branch == '"+b+"'")
	}
	return "(" + part + " && (" + strings.Join(names, " || ") + "))"
}
