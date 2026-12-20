package migrate

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/pipeline"
)

// job converts one job of w. outer is the workflow's env.
func (c *converter) job(w *Workflow, id string, outer scope, guard string) {
	j := w.Jobs[id]
	where := w.File + " jobs." + id
	name := c.names[jobKey{w.File, id}]
	out := &config.Job{}
	c.file.Jobs[name] = out
	if j == nil {
		out.Steps = []*config.Step{placeholder("this job was empty")}
		c.add(Manual, where, "empty job", "it fails until you give it steps", docOther)
		return
	}
	c.unknownKeys(where, j.Keys, "name", "needs", "if", "runs-on", "env", "defaults", "timeout-minutes",
		"continue-on-error", "strategy", "container", "services", "steps", "permissions",
		"outputs", "environment", "concurrency", "uses", "with", "secrets")
	out.Needs = c.needs(where+" needs", w, id, j.Needs)
	out.If = c.condition(where+" if", j.If, guard)
	if target := c.after[w]; target != nil {
		c.followNeeds(target, j, out)
	}
	out.RunsOn = c.runsOn(where+" runs-on", j.RunsOn)
	out.Timeout = c.minutes(where+" timeout-minutes", j.TimeoutMinutes)
	out.AllowFailure = c.flag(where+" continue-on-error", j.ContinueOnErr)
	out.WorkingDir = c.workingDir(where, w.Defaults, j.Defaults)
	out.IDToken = c.idToken(where, w, j)
	c.jobExtras(where, j)

	s := outer.inner(c.env(where+" env", j.Env))
	out.Env = s.vars
	c.strategy(where, j.Strategy, out)
	c.container(where, j.Container, out)
	c.services(where, j.Services, out)
	if j.Name != "" && j.Name != id {
		c.add(Mapped, where+" name", "not kept", "heroci shows jobs by their ID, "+name, "")
	}
	if slices.Contains(j.Keys, "uses") {
		c.add(Manual, where+" uses", "reusable workflow not converted", "copy its jobs into hero.yml; heroci's include: is planned", docActions)
		out.Steps = []*config.Step{placeholder("replace the reusable workflow " + j.Uses + " with its jobs")}
		return
	}
	for i, step := range j.Steps {
		s.secrets = append(s.secrets, c.step(fmt.Sprintf("%s steps[%d]", where, i), out, step, s)...)
	}
	if len(out.Steps) == 0 {
		out.Steps = []*config.Step{placeholder("no step of this job could be converted")}
	}
	if script := c.outputs(where+" outputs", j); script != "" {
		out.Steps = append(out.Steps, &config.Step{Name: "job outputs", Run: script})
	}
	c.addSecrets(where, out, s.secrets)
}

// needs converts needs:, leaving out what GitHub would refuse too: an
// unknown job, the job itself, a job listed twice.
func (c *converter) needs(where string, w *Workflow, id string, needs []string) []string {
	var out []string
	for _, need := range needs {
		name, ok := c.names[jobKey{w.File, need}]
		if !ok || need == id || slices.Contains(out, name) {
			c.add(Manual, where, need+" left out", "it is not another job of this workflow, or is listed twice", docOther)
			continue
		}
		out = append(out, name)
	}
	return out
}

// outputRef matches ${{ steps.<id>.outputs.<name> }}.
var outputRef = regexp.MustCompile(`^\$\{\{\s*steps\.([A-Za-z0-9_][A-Za-z0-9_-]*)\.outputs\.([A-Za-z_][A-Za-z0-9_-]*)\s*\}\}$`)

// outputs converts a job's outputs. A heroci job's outputs are everything
// its steps write to $HERO_OUTPUT: a run: step's output of the same name
// needs nothing more; any other step output is copied there by a last
// step, whose script outputs returns.
func (c *converter) outputs(where string, j *Job) string {
	var lines []string
	for _, name := range slices.Sorted(maps.Keys(j.Outputs)) {
		m := outputRef.FindStringSubmatch(strings.TrimSpace(j.Outputs[name]))
		if m == nil || !isIdent(name) || !stepID.MatchString(m[1]) {
			c.add(Manual, where+"."+name, "not converted",
				fmt.Sprintf("a heroci job's outputs are what its steps write to $HERO_OUTPUT: write %s=<value> there", name), docOutputs)
			continue
		}
		step, output := m[1], m[2]
		if output == name && slices.ContainsFunc(j.Steps, func(s *Step) bool { return s != nil && s.ID == step && s.Uses == "" }) {
			c.add(Converted, where+"."+name, "the step's output", "steps write it to $HERO_OUTPUT, which makes it the job's output", docOutputs)
			continue
		}
		lines = append(lines, fmt.Sprintf(`printf '%%s<<HERO_EOF\n%%s\nHERO_EOF\n' %s "$%s" >> "$HERO_OUTPUT"`, name, pipeline.StepOutputEnv(step, output)))
		c.add(Converted, where+"."+name, "copied to $HERO_OUTPUT by a last step", "a heroci job's outputs are what its steps write to $HERO_OUTPUT", docOutputs)
	}
	return strings.Join(lines, "\n")
}

// jobExtras reports job settings heroci handles another way.
func (c *converter) jobExtras(where string, j *Job) {
	if slices.Contains(j.Keys, "environment") {
		c.add(Manual, where+" environment", "not converted", "deploys in heroci are deploy: entries, with approvals and rollback", docDeploys)
	}
	if slices.Contains(j.Keys, "concurrency") {
		c.add(Manual, where+" concurrency", "not converted", "heroci has concurrency groups for whole runs only", docOther)
	}
	if slices.Contains(j.Keys, "permissions") {
		c.add(Mapped, where+" permissions", "not needed", "heroci talks to GitHub with its GitHub App's permissions", "")
	}
}

// addSecrets gives the job the secrets its steps use. A secret whose
// name is also set in env: would be ambiguous, which hero.yml refuses.
func (c *converter) addSecrets(where string, job *config.Job, secrets []string) {
	for _, name := range secrets {
		_, inJob := job.Env[name]
		_, inFile := c.file.Env[name]
		switch {
		case slices.Contains(job.Secrets, name):
		case inJob || inFile:
			c.add(Manual, where+" secrets", name+" not given to the job", "env: sets a variable of the same name; rename one of them", docSecrets)
		default:
			job.Secrets = append(job.Secrets, name)
		}
	}
	if len(job.Secrets) > 0 {
		c.add(Mapped, where+" secrets", "secrets: ["+strings.Join(job.Secrets, ", ")+"]",
			"add each to the server with `hero secrets set NAME`; steps get them as environment variables", docSecrets)
	}
}

// condition translates an if:, joined with the workflow's guard. A
// condition heroci cannot say disables the job or step: running it when
// GitHub would not (a release on every push) is worse than not running.
func (c *converter) condition(where, gh, guard string) string {
	cond := ""
	if gh != "" {
		var err error
		if cond, err = condition(gh); err != nil {
			c.add(Manual, where, "disabled with if: false", fmt.Sprintf("the condition %q cannot be converted: %v", gh, err), docExpressions)
			return "false"
		}
		c.add(Converted, where, cond, "", "")
	}
	switch {
	case guard == "":
		return cond
	case cond == "":
		return guard
	}
	return "(" + guard + ") && (" + cond + ")"
}

// runsOn turns runner names into heroci labels: the server has its OS and
// architecture as labels, so ubuntu-latest becomes linux.
func (c *converter) runsOn(where string, r RunsOn) []string {
	if len(r.Labels) == 0 && r.Group == "" {
		return nil
	}
	if r.Group != "" {
		c.add(Manual, where+".group", "not converted", "heroci picks machines by labels only", docRunners)
	}
	var labels []string
	for _, l := range r.Labels {
		label, ok := runnerLabel(l)
		switch {
		case strings.Contains(l, "${{"):
			c.add(Manual, where, "label "+l+" not converted", "heroci picks machines by fixed labels, not matrix values; give each OS its own job", docRunners)
		case !ok:
			c.add(Manual, where, "label "+l+" not converted", "heroci labels may only use letters, digits, '-' and '_'", docRunners)
		case label == "windows":
			// Kept, so the job fails for want of a machine instead of
			// running its Windows commands on Linux.
			c.add(Manual, where, "label "+l+" has no machine", "heroci runs jobs on Linux and macOS only; port the job or leave it on GitHub", docRunners)
			labels = appendNew(labels, label)
		case label != "":
			labels = appendNew(labels, label)
		}
	}
	if len(labels) == 0 {
		return nil
	}
	c.add(Mapped, where, "runs_on: ["+strings.Join(labels, ", ")+"]",
		"the job runs on the server or an agent with these labels, with the tools installed there, not on a GitHub image", docRunners)
	return labels
}

// runnerLabel maps one runs-on value; "" means the label is dropped.
func runnerLabel(l string) (string, bool) {
	lower := strings.ToLower(l)
	switch {
	case strings.HasPrefix(lower, "ubuntu-") || lower == "linux":
		return "linux", true
	case strings.HasPrefix(lower, "macos-") || lower == "macos":
		return "darwin", true
	case strings.HasPrefix(lower, "windows-") || lower == "windows":
		return "windows", true
	case lower == "x64":
		return "amd64", true
	case lower == "arm64":
		return "arm64", true
	case lower == "self-hosted":
		return "", true
	}
	return l, labelName.MatchString(l)
}

// minutes converts timeout-minutes.
func (c *converter) minutes(where, value string) config.Duration {
	if value == "" {
		return 0
	}
	n, err := strconv.ParseFloat(value, 64)
	if err != nil || n <= 0 {
		c.add(Manual, where, "not converted", "heroci timeouts are fixed durations; the default is used", docExpressions)
		return 0
	}
	d := config.Duration(time.Duration(n * float64(time.Minute)))
	text, _ := d.MarshalYAML()
	c.add(Converted, where, fmt.Sprintf("timeout: %s", text), "", "")
	return d
}

// flag converts continue-on-error.
func (c *converter) flag(where, value string) bool {
	switch value {
	case "", "false":
		return false
	case "true":
		c.add(Converted, where, "allow_failure: true", "", "")
		return true
	}
	c.add(Manual, where, "not converted", "heroci's allow_failure is true or false, not an expression", docExpressions)
	return false
}

// workingDir converts defaults.run.working-directory; the job's wins.
func (c *converter) workingDir(where string, defaults ...*Defaults) string {
	dir := ""
	for _, d := range defaults {
		if d == nil {
			continue
		}
		if d.Run.WorkingDir != "" {
			dir = d.Run.WorkingDir
		}
		if d.Run.Shell != "" {
			c.add(Mapped, where+" defaults.run.shell", "not kept", "steps run with sh -e; bash-only scripts were wrapped in bash -c", docShell)
		}
	}
	return dir
}

// placeholder is a step that fails with a message, standing in for one
// that could not be converted, so the gap cannot pass unnoticed.
func placeholder(message string) *config.Step {
	return &config.Step{
		Name: "TODO: " + message,
		Run:  "echo " + shellQuote("hero migrate: "+message+"; see the migration report") + " >&2\nexit 1",
	}
}
