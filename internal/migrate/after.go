package migrate

import (
	"path"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
)

// follows finds, for each workflow started by on.workflow_run, the
// workflow it waits for. In one hero.yml that becomes needs: the
// follower's first jobs need every job of the workflow before it, and run
// on that workflow's events.
func (c *converter) follows(workflows []*Workflow) map[*Workflow]*Workflow {
	out := map[*Workflow]*Workflow{}
	for _, w := range workflows {
		ev, ok := w.On.ByName["workflow_run"]
		if !ok {
			continue
		}
		where := w.File + " on.workflow_run"
		var target *Workflow
		if ev != nil && len(ev.Workflows) == 1 {
			target = findWorkflow(workflows, ev.Workflows[0])
		}
		if target == nil || target == w {
			c.add(Manual, where, "not converted",
				"heroci converts workflow_run on one workflow converted with it; to run after another repository, use on.after", docTriggers)
			continue
		}
		out[w] = target
		c.add(Converted, where, "jobs need the jobs of "+target.File, "in one hero.yml, a workflow that runs after another is jobs that need its jobs", docTriggers)
		if slices.Contains(ev.Types, "requested") || slices.Contains(ev.Types, "in_progress") {
			c.add(Mapped, where+".types", "runs once "+target.File+"'s jobs end", "heroci has no job that starts with another; it waits for it to end", docTriggers)
		}
	}
	return out
}

// findWorkflow finds a workflow by its name, as workflow_run does, or by
// its file.
func findWorkflow(workflows []*Workflow, name string) *Workflow {
	for _, w := range workflows {
		stem := strings.TrimSuffix(strings.TrimSuffix(w.File, ".yml"), ".yaml")
		if w.Name == name || w.File == name || stem == name || path.Base(name) == w.File {
			return w
		}
	}
	return nil
}

// followTriggers gives a follower the triggers of the workflow it waits
// for: its jobs run in the same runs. branches narrows them, as
// workflow_run's branches filters the other workflow's branch.
func (c *converter) followTriggers(where string, own, target config.Triggers, branches []string) config.Triggers {
	t := c.union(where, own, target)
	if len(branches) == 0 {
		return t
	}
	if t.Push != nil {
		push := *t.Push
		push.Branches = branches
		t.Push = &push
	}
	if t.PullRequest != nil {
		t.PullRequest = nil
		c.add(Manual, where+".branches", "pull request runs left out",
			"workflow_run's branches filters a pull request's own branch; heroci's pull_request filter is on the branch it merges into", docTriggers)
	}
	return t
}

// followNeeds makes a follower's first jobs need the other workflow's
// jobs. A job without if: runs however they ended, as workflow_run's
// completed does; github.event.workflow_run.conclusion becomes success()
// or failure().
func (c *converter) followNeeds(target *Workflow, j *Job, out *config.Job) {
	if len(out.Needs) > 0 {
		return
	}
	for _, id := range target.JobOrder {
		out.Needs = append(out.Needs, c.names[jobKey{target.File, id}])
	}
	if j.If == "" {
		if out.If == "" {
			out.If = "always()"
		} else {
			out.If = "(" + out.If + ") && always()"
		}
	}
}
