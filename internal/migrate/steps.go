package migrate

import (
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
)

// step converts one step and adds it to job. It returns the secrets the
// step uses. outer is the workflow's and job's env.
func (c *converter) step(where string, job *config.Job, s *Step, outer scope) []string {
	if s == nil {
		return nil
	}
	c.unknownKeys(where, s.Keys, "id", "name", "if", "uses", "with", "run", "shell",
		"working-directory", "env", "timeout-minutes", "continue-on-error")
	if s.Uses != "" {
		return c.action(where, job, s)
	}
	own := c.env(where+" env", s.Env)
	script, secrets := c.script(where, s.Run)
	if s.Shell != "" && s.Shell != "sh" && s.Shell != "bash" {
		c.add(Manual, where+" shell", "shell "+s.Shell+" not converted", "heroci runs steps with sh -e; call "+s.Shell+" from the script", docShell)
	}
	if exports := slices.Concat(outer.exports, own.exports); len(exports) > 0 {
		script = strings.Join(exports, "\n") + "\n" + script
	}
	name, _, _ := shellVars(s.Name)
	job.Steps = append(job.Steps, &config.Step{
		Name:         name,
		Run:          script,
		If:           c.condition(where+" if", s.If),
		Env:          own.vars,
		Timeout:      c.minutes(where+" timeout-minutes", s.TimeoutMinutes),
		AllowFailure: c.flag(where+" continue-on-error", s.ContinueOnErr),
		WorkingDir:   s.WorkingDir,
	})
	return slices.Concat(own.secrets, secrets)
}

// script translates a run: script and reports what it cannot.
func (c *converter) script(where, run string) (string, []string) {
	script, secrets, unknown := shellVars(run)
	if len(unknown) > 0 {
		c.add(Manual, where+" run", "uses "+strings.Join(unknown, ", "),
			"heroci has no such value; the step fails until you replace it", docExpressions)
	}
	return script, secrets
}

// action converts a uses: step.
func (c *converter) action(where string, job *config.Job, s *Step) []string {
	c.add(Manual, where, "action "+s.Uses+" not converted",
		"replace it with the commands it runs; support for marketplace actions is planned", docActions)
	job.Steps = append(job.Steps, placeholder("replace the action "+s.Uses+" with commands"))
	return nil
}
