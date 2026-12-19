package config

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/actions"
	"github.com/clickTwice26/heroci/internal/cron"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/expr"
	"github.com/clickTwice26/heroci/internal/glob"
)

var (
	// Job and matrix names appear in logs, file paths and env vars, so keep them simple.
	namePattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// JobNames returns the job names of f, sorted, so output is always in the same order.
func JobNames(f *File) []string {
	return sortedKeys(f.Jobs)
}

func (c *checker) checkJob(f *File, name string) {
	path := []string{"jobs", name}
	job := f.Jobs[name]
	if job == nil {
		c.add(errcode.ConfigInvalid, path, "job is empty; add `steps:`")
		return
	}
	if !namePattern.MatchString(name) {
		c.add(errcode.ConfigInvalid, path, "job name may only use letters, digits, '-' and '_'")
	}
	if job.Timeout < 0 {
		c.add(errcode.ConfigInvalid, at(path, "timeout"), "must be positive")
	}
	c.checkEnv(at(path, "env"), job.Env)
	c.checkSecrets(at(path, "secrets"), job.Secrets, f.Env, job.Env)
	c.checkIf(at(path, "if"), job.If)
	c.checkNeeds(f, name, job.Needs)
	c.checkMatrix(at(path, "matrix"), job.Matrix)
	c.checkCaches(at(path, "cache"), job.Cache)
	c.checkArtifacts(at(path, "artifacts"), job.Artifacts)
	c.checkContainers(path, job)
	for _, label := range job.RunsOn {
		if !namePattern.MatchString(label) {
			c.add(errcode.ConfigInvalid, at(path, "runs_on"), "label %q may only use letters, digits, '-' and '_'", label)
		}
	}

	if len(job.Steps) == 0 {
		c.add(errcode.ConfigInvalid, path, "at least one step is required")
	}
	ids := map[string]bool{}
	for i, step := range job.Steps {
		p := at(path, "steps", fmt.Sprintf("[%d]", i))
		c.checkStep(p, step)
		if step != nil && step.ID != "" {
			if ids[step.ID] {
				c.add(errcode.ConfigInvalid, at(p, "id"), "another step of the job has the id %q", step.ID)
			}
			ids[step.ID] = true
		}
	}
}

func (c *checker) checkNeeds(f *File, job string, needs []string) {
	path := []string{"jobs", job, "needs"}
	seen := map[string]bool{}
	for _, need := range needs {
		switch {
		case need == job:
			c.add(errcode.DependencyCycle, path, "job %q cannot need itself", job)
		case !hasKey(f.Jobs, need):
			c.add(errcode.UnknownJob, path, "unknown job %q", need)
		case seen[need]:
			c.add(errcode.ConfigInvalid, path, "%q is listed twice", need)
		}
		seen[need] = true
	}
}

func (c *checker) checkMatrix(path []string, matrix Matrix) {
	for _, key := range sortedKeys(matrix.Values) {
		if !namePattern.MatchString(key) {
			c.add(errcode.ConfigInvalid, at(path, key), "matrix key may only use letters, digits, '-' and '_'")
		}
		if len(matrix.Values[key]) == 0 {
			c.add(errcode.ConfigInvalid, at(path, key), "needs at least one value")
		}
	}
	for i, entry := range matrix.Include {
		p := at(path, "include", fmt.Sprintf("[%d]", i))
		if len(entry) == 0 {
			c.add(errcode.ConfigInvalid, p, "an include entry needs at least one key")
		}
		for _, key := range sortedKeys(entry) {
			if !namePattern.MatchString(key) {
				c.add(errcode.ConfigInvalid, at(p, key), "matrix key may only use letters, digits, '-' and '_'")
			}
		}
	}
	for i, entry := range matrix.Exclude {
		p := at(path, "exclude", fmt.Sprintf("[%d]", i))
		if len(entry) == 0 {
			c.add(errcode.ConfigInvalid, p, "an exclude entry needs at least one key")
		}
		for _, key := range sortedKeys(entry) {
			if _, ok := matrix.Values[key]; !ok {
				c.add(errcode.ConfigInvalid, at(p, key), "exclude can only name the matrix's own keys %v", sortedKeys(matrix.Values))
			}
		}
	}
}

func (c *checker) checkStep(path []string, step *Step) {
	if step == nil || (strings.TrimSpace(step.Run) == "") == (step.Uses == "") {
		c.add(errcode.ConfigInvalid, path, "step needs a `run:` command or an action to `uses:`, not both")
		return
	}
	if step.Uses != "" {
		if _, err := actions.ParseRef(step.Uses); err != nil {
			c.add(errcode.ConfigInvalid, at(path, "uses"), "%v", err)
		}
		if len(step.Inputs) > 0 {
			c.add(errcode.ConfigInvalid, at(path, "inputs"), "an action step cannot be skipped by its inputs")
		}
	} else if len(step.With) > 0 {
		c.add(errcode.ConfigInvalid, at(path, "with"), "with: gives inputs to an action; this step has no `uses:`")
	}
	if step.ID != "" && !namePattern.MatchString(step.ID) {
		c.add(errcode.ConfigInvalid, at(path, "id"), "a step id may only use letters, digits, '-' and '_'")
	}
	if step.Timeout < 0 {
		c.add(errcode.ConfigInvalid, at(path, "timeout"), "must be positive")
	}
	c.checkEnv(at(path, "env"), step.Env)
	c.checkIf(at(path, "if"), step.If)
	c.checkPatterns(at(path, "inputs"), step.Inputs)
}

// checkPatterns checks file patterns such as inputs, cache and artifact paths.
func (c *checker) checkPatterns(path []string, patterns []string) {
	for _, pattern := range patterns {
		if err := glob.Valid(pattern); err != nil {
			c.add(errcode.ConfigInvalid, path, "%v", err)
		}
	}
}

// checkIf catches syntax errors early. Names are checked when the
// expression runs, because they depend on the run (branch, matrix, ...).
func (c *checker) checkIf(path []string, src string) {
	if src == "" {
		return
	}
	if _, err := expr.Compile(src); err != nil {
		c.add(errcode.ExpressionSyntax, path, "%v", errors.Unwrap(err))
	}
}

func (c *checker) checkEnv(path []string, env map[string]string) {
	for _, key := range sortedKeys(env) {
		if !envKeyPattern.MatchString(key) {
			c.add(errcode.ConfigInvalid, at(path, key), "%q is not a valid environment variable name", key)
		}
		if strings.HasPrefix(key, "HERO_") {
			c.add(errcode.ConfigInvalid, at(path, key), "names starting with HERO_ are reserved for heroci")
		}
	}
}

// checkSecrets checks secret names. A name may not also be set in env:
// which value a step got would be a guess.
func (c *checker) checkSecrets(path []string, names []string, envs ...map[string]string) {
	seen := map[string]bool{}
	for _, name := range names {
		switch {
		case !envKeyPattern.MatchString(name):
			c.add(errcode.ConfigInvalid, path, "%q is not a valid environment variable name", name)
		case strings.HasPrefix(name, "HERO_"):
			c.add(errcode.ConfigInvalid, path, "names starting with HERO_ are reserved for heroci")
		case seen[name]:
			c.add(errcode.ConfigInvalid, path, "%s is listed twice", name)
		}
		seen[name] = true
		for _, env := range envs {
			if _, ok := env[name]; ok {
				c.add(errcode.ConfigInvalid, path, "%s is also set in env; remove one of them", name)
			}
		}
	}
}

// hasKey reports whether a job key exists, even with an empty (nil) body.
func hasKey(jobs map[string]*Job, name string) bool {
	_, ok := jobs[name]
	return ok
}

// sortedKeys returns the keys of m in order, so problems are reported in a stable order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// at returns a new path with more segments appended. It never changes path.
func at(path []string, more ...string) []string {
	return append(slices.Clone(path), more...)
}

// groupVar finds ${name} in a concurrency group.
var groupVar = regexp.MustCompile(`\$\{([^}]*)\}`)

func (c *checker) checkConcurrency(conc *Concurrency) {
	if conc == nil {
		return
	}
	path := []string{"concurrency", "group"}
	if strings.TrimSpace(conc.Group) == "" {
		c.add(errcode.ConfigInvalid, path, "a group name is required, e.g. \"deploy-${branch}\"")
		return
	}
	for _, m := range groupVar.FindAllStringSubmatch(conc.Group, -1) {
		if !slices.Contains(GroupVars, m[1]) {
			c.add(errcode.ConfigInvalid, path, "unknown ${%s}; use %s", m[1], strings.Join(GroupVars, ", "))
		}
	}
}

func (c *checker) checkInputs(manual *Manual) {
	if manual == nil {
		return
	}
	for _, name := range sortedKeys(manual.Inputs) {
		path := []string{"on", "manual", "inputs", name}
		in := manual.Inputs[name]
		switch {
		case !envKeyPattern.MatchString(name):
			c.add(errcode.ConfigInvalid, path, "input names may only use letters, digits and '_', and not start with a digit")
		case in == nil:
			continue
		case in.Default != "" && len(in.Options) > 0 && !slices.Contains(in.Options, in.Default):
			c.add(errcode.ConfigInvalid, at(path, "default"), "%q is not one of the options %v", in.Default, in.Options)
		case in.Required && in.Default != "":
			c.add(errcode.ConfigInvalid, path, "an input is either required or has a default, not both")
		}
	}
}

func (c *checker) checkSchedules(schedules []string) {
	for i, expr := range schedules {
		if _, err := cron.Parse(expr); err != nil {
			c.add(errcode.ConfigInvalid, []string{"on", "schedule", fmt.Sprintf("[%d]", i)}, "%v", err)
		}
	}
}

// checkTriggerPaths checks on.push.paths and on.pull_request.paths: file
// patterns, each of which may start with "!" to leave files out again.
func (c *checker) checkTriggerPaths(path []string, filter *BranchFilter) {
	if filter == nil {
		return
	}
	for i, p := range filter.Paths {
		pattern, negated := strings.CutPrefix(p, "!")
		if err := glob.Valid(pattern); err != nil {
			c.add(errcode.ConfigInvalid, at(path, fmt.Sprintf("[%d]", i)), "%v", err)
		} else if negated && i == 0 {
			c.add(errcode.ConfigInvalid, at(path, "[0]"), "%q leaves files out, but nothing is selected before it: start with a pattern such as \"**\"", p)
		}
	}
}

// repoPattern is owner/name as GitHub allows it.
var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func (c *checker) checkAfter(after []*After) {
	for i, a := range after {
		p := []string{"on", "after", fmt.Sprintf("[%d]", i)}
		if a == nil || !repoPattern.MatchString(a.Repo) {
			c.add(errcode.ConfigInvalid, at(p, "repo"), "needs `repo: owner/name`, another repository on the same server")
			continue
		}
		for _, s := range a.Status {
			if !slices.Contains(AfterStatus, s) {
				c.add(errcode.ConfigInvalid, at(p, "status"), "%q is not one of %v", s, AfterStatus)
			}
		}
		for _, b := range a.Branches {
			if _, err := path.Match(b, ""); err != nil {
				c.add(errcode.ConfigInvalid, at(p, "branches"), "%q is not a valid pattern", b)
			}
		}
	}
}

func (c *checker) checkCaches(path []string, caches []*Cache) {
	for i, cache := range caches {
		p := at(path, fmt.Sprintf("[%d]", i))
		if cache == nil || len(cache.Key) == 0 || len(cache.Paths) == 0 {
			c.add(errcode.ConfigInvalid, p, "a cache needs `key:` (files it depends on) and `paths:` (what to keep)")
			continue
		}
		c.checkPatterns(at(p, "key"), cache.Key)
		c.checkPaths(at(p, "paths"), cache.Paths)
	}
}

// checkPaths checks plain paths in the repository, such as cache and
// artifact paths: relative, no wildcards, no "~".
func (c *checker) checkPaths(path []string, paths []string) {
	for _, p := range paths {
		switch {
		case strings.HasPrefix(p, "~"):
			c.add(errcode.ConfigInvalid, path, "%q: paths are relative to the repository; your home directory already persists on the server", p)
		case strings.ContainsAny(p, "*?["):
			c.add(errcode.ConfigInvalid, path, "%q: list directories or files, without wildcards", p)
		default:
			if err := glob.Valid(p); err != nil {
				c.add(errcode.ConfigInvalid, path, "%v", err)
			}
		}
	}
}

func (c *checker) checkArtifacts(path []string, a *Artifacts) {
	if a == nil {
		return
	}
	if len(a.Paths) == 0 {
		c.add(errcode.ConfigInvalid, path, "artifacts need `paths:`")
	}
	c.checkPaths(at(path, "paths"), a.Paths)
	if a.When != "" && !slices.Contains(ArtifactWhen, a.When) {
		c.add(errcode.ConfigInvalid, at(path, "when"), "must be one of %s", strings.Join(ArtifactWhen, ", "))
	}
	if a.Retention < 0 {
		c.add(errcode.ConfigInvalid, at(path, "retention"), "must be positive")
	}
}

func (c *checker) checkContainers(path []string, job *Job) {
	if job.Container != nil && strings.TrimSpace(job.Container.Image) == "" {
		c.add(errcode.ConfigInvalid, at(path, "container"), "needs an image, e.g. golang:1.27")
	}
	for _, name := range sortedKeys(job.Services) {
		p := at(path, "services", name)
		svc := job.Services[name]
		switch {
		case !namePattern.MatchString(name):
			c.add(errcode.ConfigInvalid, p, "service names may only use letters, digits, '-' and '_'")
		case svc == nil || strings.TrimSpace(svc.Image) == "":
			c.add(errcode.ConfigInvalid, p, "a service needs an image, e.g. postgres:17")
			continue
		}
		c.checkEnv(at(p, "env"), svc.Env)
		for _, port := range svc.Ports {
			if port < 1 || port > 65535 {
				c.add(errcode.ConfigInvalid, at(p, "ports"), "%d is not a port", port)
			}
		}
	}
}
