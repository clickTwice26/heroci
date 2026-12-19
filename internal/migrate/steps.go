package migrate

import (
	"regexp"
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
	script = c.shell(where, s.Shell, script)
	if exports := slices.Concat(outer.exports, own.exports); len(exports) > 0 {
		script = strings.Join(exports, "\n") + "\n" + script
	}
	name, _, _ := shellVars(s.Name)
	job.Steps = append(job.Steps, &config.Step{
		Name:         name,
		Run:          script,
		If:           c.condition(where+" if", s.If, ""),
		Env:          own.vars,
		Timeout:      c.minutes(where+" timeout-minutes", s.TimeoutMinutes),
		AllowFailure: c.flag(where+" continue-on-error", s.ContinueOnErr),
		WorkingDir:   s.WorkingDir,
	})
	return slices.Concat(own.secrets, secrets)
}

// githubVars are GitHub's default variables that heroci also sets.
var githubVars = regexp.MustCompile(`(\$\{?)GITHUB_(SHA|REF_NAME|WORKSPACE|EVENT_NAME|JOB)\b`)

var heroNames = map[string]string{
	"SHA": "HERO_SHA", "REF_NAME": "HERO_BRANCH", "WORKSPACE": "HERO_WORKSPACE",
	"EVENT_NAME": "HERO_EVENT", "JOB": "HERO_JOB",
}

// githubFiles are the files GitHub reads after a step to set outputs,
// variables and the summary.
var githubFiles = regexp.MustCompile(`\bGITHUB_(OUTPUT|ENV|PATH|STEP_SUMMARY|STATE)\b`)

// otherVars are GitHub and runner variables heroci does not set.
var otherVars = regexp.MustCompile(`\$\{?(GITHUB|RUNNER)_[A-Z_]+`)

// script translates a run: script and reports what it cannot.
func (c *converter) script(where, run string) (string, []string) {
	script, secrets, unknown := shellVars(run)
	if len(unknown) > 0 {
		c.add(Manual, where+" run", "uses "+strings.Join(unknown, ", "),
			"heroci has no such value; the step fails until you replace it", docExpressions)
	}
	if githubVars.MatchString(script) {
		script = githubVars.ReplaceAllStringFunc(script, func(m string) string {
			sub := githubVars.FindStringSubmatch(m)
			return sub[1] + heroNames[sub[2]]
		})
		c.add(Mapped, where+" run", "GITHUB_* variables renamed to HERO_*", "heroci sets the same values under its own names", docExpressions)
	}
	if files := githubFiles.FindAllString(script, -1); len(files) > 0 {
		c.add(Manual, where+" run", "writes "+strings.Join(appendNew(nil, files...), ", "),
			"heroci does not read these files; pass values between steps in files of your own", docOutputs)
	} else if vars := otherVars.FindAllString(script, -1); len(vars) > 0 {
		c.add(Manual, where+" run", "uses "+strings.Join(appendNew(nil, vars...), ", "), "heroci does not set these variables", docExpressions)
	}
	return script, secrets
}

// bashOnly spots syntax that sh (dash on Debian and Ubuntu) rejects but
// bash, GitHub's default shell, accepts.
var bashOnly = regexp.MustCompile(`\[\[|pipefail|<\(|>\(|\bsource\s|\w+=\(|\bfunction\s|\$'|\$\{\w+(//|/|:[0-9])`)

// shell keeps the script's meaning under heroci's sh -e. GitHub runs
// scripts with bash, so a script that needs bash is wrapped in it.
func (c *converter) shell(where, shell, script string) string {
	switch {
	case shell == "bash":
		c.add(Mapped, where+" shell", "wrapped in bash -eo pipefail -c", "heroci runs steps with sh -e", docShell)
		return "bash -eo pipefail -c " + shellQuote(script)
	case shell == "" && bashOnly.MatchString(script):
		c.add(Mapped, where+" run", "wrapped in bash -e -c", "the script uses bash-only syntax, and heroci runs steps with sh -e", docShell)
		return "bash -e -c " + shellQuote(script)
	case shell == "" || shell == "sh":
		return script
	}
	c.add(Manual, where+" shell", "shell "+shell+" not converted", "heroci runs steps with sh -e; call "+shell+" from the script", docShell)
	return script
}

// action converts a uses: step.
func (c *converter) action(where string, job *config.Job, s *Step) []string {
	c.add(Manual, where, "action "+s.Uses+" not converted",
		"replace it with the commands it runs; support for marketplace actions is planned", docActions)
	job.Steps = append(job.Steps, placeholder("replace the action "+s.Uses+" with commands"))
	return nil
}
