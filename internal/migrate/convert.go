package migrate

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
)

// Result is a converted pipeline and the report of how it was made.
type Result struct {
	File   *config.File
	YAML   []byte // File as hero.yml, already checked by config.Parse
	Report Report
}

// Convert turns workflows into one hero.yml. The result is always a valid
// hero.yml: what cannot be converted is left out, disabled or replaced by
// a step that fails, and listed in the report.
func Convert(workflows []*Workflow) (*Result, error) {
	if len(workflows) == 0 {
		return nil, errors.New("no workflows to convert")
	}
	c := &converter{file: &config.File{Version: config.SupportedVersion, Jobs: map[string]*config.Job{}}}
	c.names = c.jobNames(workflows)
	c.single = len(workflows) == 1
	c.after = c.follows(workflows)
	guards := c.triggers(workflows)
	for _, w := range workflows {
		c.workflow(w, guards[w])
	}
	c.breakCycles()
	out, err := config.Marshal(c.file)
	if err != nil {
		return nil, err
	}
	if _, err := config.Parse(out); err != nil {
		return nil, fmt.Errorf("the converted hero.yml is not valid (a bug in hero migrate, please report it): %w", err)
	}
	return &Result{File: c.file, YAML: out, Report: c.report}, nil
}

// Names hero.yml accepts, as in package config.
var (
	envName   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	labelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
)

type converter struct {
	file   *config.File
	report Report
	names  map[jobKey]string       // heroci job name of each workflow job
	single bool                    // one workflow: its env and settings are the file's
	after  map[*Workflow]*Workflow // a workflow_run follower → the workflow it waits for
}

func (c *converter) add(kind Kind, where, what, why, doc string) {
	c.report.Items = append(c.report.Items, Item{Kind: kind, Where: where, What: what, Why: why, Doc: doc})
}

// jobKey names a job across workflows: job IDs are only unique in one file.
type jobKey struct{ file, id string }

// jobNames gives each job its heroci name: its ID, or, when two
// workflows use the same ID, the workflow file's name, a dash and the ID.
// Characters heroci does not allow in names become dashes.
func (c *converter) jobNames(workflows []*Workflow) map[jobKey]string {
	count := map[string]int{}
	for _, w := range workflows {
		for _, id := range w.JobOrder {
			count[id]++
		}
	}
	names := map[jobKey]string{}
	used := map[string]bool{}
	for _, w := range workflows {
		for _, id := range w.JobOrder {
			name := id
			if count[id] > 1 {
				name = strings.TrimSuffix(strings.TrimSuffix(w.File, ".yml"), ".yaml") + "-" + id
			}
			name = uniqueName(plainName(name), used)
			if name != id {
				c.add(Mapped, w.File+" jobs."+id, "renamed "+name, "heroci job names are unique in hero.yml and use letters, digits, '-' and '_'", "")
			}
			names[jobKey{w.File, id}] = name
		}
	}
	return names
}

// breakCycles removes needs that form a loop (a → b → a), which GitHub
// refuses and in which no job could ever start.
func (c *converter) breakCycles() {
	const visiting, done = 1, 2
	state := map[string]int{}
	var visit func(name string)
	visit = func(name string) {
		state[name] = visiting
		job := c.file.Jobs[name]
		for _, need := range slices.Clone(job.Needs) {
			switch state[need] {
			case 0:
				visit(need)
			case visiting:
				job.Needs = slices.DeleteFunc(job.Needs, func(n string) bool { return n == need })
				c.add(Manual, "jobs."+name+" needs", need+" left out", "the jobs need each other in a loop", docOther)
			}
		}
		state[name] = done
	}
	for _, name := range slices.Sorted(maps.Keys(c.file.Jobs)) {
		if state[name] == 0 {
			visit(name)
		}
	}
}

// plainName replaces what heroci names do not allow.
func plainName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') || ('0' <= r && r <= '9') {
			return r
		}
		return '-'
	}, s)
	if s = strings.TrimLeft(s, "-_"); s == "" {
		return "job"
	}
	return s
}

// uniqueName adds a number to name until no other job has it.
func uniqueName(name string, used map[string]bool) string {
	out := name
	for i := 2; used[out]; i++ {
		out = fmt.Sprintf("%s-%d", name, i)
	}
	used[out] = true
	return out
}

// workflow converts the settings of one workflow and its jobs. guard is
// an `if:` that keeps its jobs to its own events, when it was merged with
// other workflows.
func (c *converter) workflow(w *Workflow, guard string) {
	c.unknownKeys(w.File, w.Keys, "name", "on", "env", "defaults", "concurrency", "jobs", "permissions", "run-name")
	if slices.Contains(w.Keys, "permissions") {
		c.add(Mapped, w.File+" permissions", "not needed", "heroci talks to GitHub with its GitHub App's permissions", "")
	}
	if slices.Contains(w.Keys, "run-name") {
		c.add(Mapped, w.File+" run-name", "not kept", "heroci names runs by their number, event and commit", "")
	}
	scope := c.env(w.File+" env", w.Env)
	if c.single {
		c.file.Env, scope.vars = scope.vars, nil
	} else if len(scope.vars) > 0 {
		c.add(Mapped, w.File+" env", "set on each of its jobs", "hero.yml's own env: is shared by the jobs of every workflow", "")
	}
	c.concurrency(w)
	c.add(Mapped, w.File, "run: steps use sh -e",
		"GitHub runs them with bash; scripts that use bash-only syntax were wrapped in bash -c (bash must be installed)", docShell)
	for _, id := range w.JobOrder {
		c.job(w, id, scope, guard)
	}
}

// unknownKeys reports keys the converter does not read.
func (c *converter) unknownKeys(where string, keys []string, known ...string) {
	for _, k := range keys {
		if !slices.Contains(known, k) {
			c.add(Manual, where+" "+k, "not converted", "heroci has no equivalent of this setting", docOther)
		}
	}
}

// concurrency converts the workflow's concurrency group. heroci groups
// may use ${branch}, ${event} and ${repo}.
func (c *converter) concurrency(w *Workflow) {
	if w.Concurrency == nil {
		return
	}
	where := w.File + " concurrency"
	if c.file.Concurrency != nil {
		c.add(Manual, where, "not converted", "hero.yml has one concurrency group, taken from another workflow", docOther)
		return
	}
	group, ok := concurrencyGroup(w.Concurrency.Group, w)
	cancel := w.Concurrency.CancelInProgress
	if !ok || (cancel != "" && cancel != "true" && cancel != "false") {
		c.add(Manual, where, "not converted", "the group or cancel-in-progress uses an expression heroci groups cannot use", docExpressions)
		return
	}
	c.file.Concurrency = &config.Concurrency{Group: group, CancelInProgress: cancel == "true"}
	c.add(Converted, where, "concurrency group "+group, "", "")
}

func concurrencyGroup(group string, w *Workflow) (string, bool) {
	ok := true
	out := interpolation.ReplaceAllStringFunc(group, func(m string) string {
		switch interpolation.FindStringSubmatch(m)[1] {
		case "github.ref", "github.ref_name", "github.head_ref":
			return "${branch}"
		case "github.event_name":
			return "${event}"
		case "github.repository":
			return "${repo}"
		case "github.workflow":
			if w.Name != "" {
				return w.Name
			}
			return w.File
		}
		ok = false
		return m
	})
	return out, ok
}

// scope is what an env: map turned into: plain variables, export lines
// for values heroci cannot expand, and the secrets the values use.
type scope struct {
	vars    map[string]string
	exports []string
	secrets []string
}

// inner returns the scope of a job or step inside s: variables and
// exports of both, the inner ones last so they win.
func (s scope) inner(in scope) scope {
	vars := maps.Clone(s.vars)
	if vars == nil {
		vars = map[string]string{}
	}
	maps.Copy(vars, in.vars)
	return scope{
		vars:    vars,
		exports: slices.Concat(s.exports, in.exports),
		secrets: slices.Concat(s.secrets, in.secrets),
	}
}

// env converts an env: map. heroci does not expand anything in env:, so
// a value with ${{ }} becomes an export line at the top of each step,
// where the shell expands the translated variables. A value that is just
// a secret of the same name becomes a secret.
func (c *converter) env(where string, in map[string]string) scope {
	var s scope
	for _, key := range slices.Sorted(maps.Keys(in)) {
		value := in[key]
		switch {
		case !envName.MatchString(key) || strings.HasPrefix(key, "HERO_"):
			c.add(Manual, where+"."+key, "not converted", "heroci reserves HERO_ names and needs plain variable names", docOther)
		case !strings.Contains(value, "${{"):
			if s.vars == nil {
				s.vars = map[string]string{}
			}
			s.vars[key] = value
		case strings.TrimSpace(value) == "${{ secrets."+key+" }}":
			s.secrets = append(s.secrets, key)
			c.add(Mapped, where+"."+key, "now secrets: ["+key+"]", "heroci gives a secret to steps under its own name; add it with `hero secrets set "+key+"`", docSecrets)
		default:
			line, secrets, unknown := exportLine(key, value)
			s.exports = append(s.exports, line)
			s.secrets = append(s.secrets, secrets...)
			if len(unknown) > 0 {
				c.add(Manual, where+"."+key, "uses "+strings.Join(unknown, ", "), "heroci has no such value; the step fails until you replace it", docExpressions)
			} else {
				c.add(Mapped, where+"."+key, "set at the top of each step", "heroci does not expand expressions in env:, so the shell sets it", docExpressions)
			}
		}
	}
	return s
}

// exportLine writes `export KEY="value"`, with expressions as shell
// variables and everything else quoted as it was.
func exportLine(key, value string) (line string, secrets, unknown []string) {
	var b strings.Builder
	last := 0
	for _, m := range interpolation.FindAllStringSubmatchIndex(value, -1) {
		b.WriteString(escapeDouble(value[last:m[0]]))
		ref := value[m[2]:m[3]]
		if name, secret, ok := shellVar(ref); ok {
			b.WriteString("${" + name + "}")
			if secret {
				secrets = append(secrets, name)
			}
		} else {
			b.WriteString(value[m[0]:m[1]])
			unknown = append(unknown, value[m[0]:m[1]])
		}
		last = m[1]
	}
	b.WriteString(escapeDouble(value[last:]))
	return "export " + key + `="` + b.String() + `"`, secrets, unknown
}

// escapeDouble quotes s for the inside of a shell double-quoted string.
func escapeDouble(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(s)
}

// shellQuote quotes s for the shell, as one word.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
