package migrate

import (
	"fmt"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
)

// job converts one job of w. outer is the workflow's env.
func (c *converter) job(w *Workflow, id string, outer scope) {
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
	c.unknownKeys(where, j.Keys, "name", "needs", "if", "env", "steps", "uses", "with", "secrets")
	for _, need := range j.Needs {
		out.Needs = append(out.Needs, c.names[jobKey{w.File, need}])
	}
	out.If = c.condition(where+" if", j.If)

	s := outer.inner(c.env(where+" env", j.Env))
	out.Env = s.vars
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
	c.addSecrets(where, out, s.secrets)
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

// condition translates an if:. A condition heroci cannot say disables
// the job or step: running it when GitHub would not (a release on every
// push) is worse than not running.
func (c *converter) condition(where, gh string) string {
	if gh == "" {
		return ""
	}
	cond, err := condition(gh)
	if err != nil {
		c.add(Manual, where, "disabled with if: false", fmt.Sprintf("the condition %q cannot be converted: %v", gh, err), docExpressions)
		return "false"
	}
	c.add(Converted, where, cond, "", "")
	return cond
}

// placeholder is a step that fails with a message, standing in for one
// that could not be converted, so the gap cannot pass unnoticed.
func placeholder(message string) *config.Step {
	return &config.Step{
		Name: "TODO: " + message,
		Run:  "echo " + shellQuote("hero migrate: "+message+"; see the migration report") + " >&2\nexit 1",
	}
}
