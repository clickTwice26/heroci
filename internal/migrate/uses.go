package migrate

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/actions"
	"github.com/clickTwice26/heroci/internal/config"
)

var (
	// stepID is what hero.yml allows as a step's id.
	stepID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	// actionExpr finds the ${{ }} of an action's inputs, which heroci
	// evaluates as GitHub does.
	actionExpr = regexp.MustCompile(`\$\{\{(.*?)\}\}`)
	// missingValue finds what heroci has no value for in an action's inputs.
	missingValue = regexp.MustCompile(`\b(?:vars|strategy)\.[A-Za-z_]*|hashFiles\(|github\.event\.[A-Za-z_]+`)
	secretUse    = regexp.MustCompile(`\bsecrets\.([A-Za-z_][A-Za-z0-9_]*)`)
	eventInput   = regexp.MustCompile(`\bgithub\.event\.inputs\.([A-Za-z_][A-Za-z0-9_-]*)`)
	fullSHA      = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// uses keeps an action step: heroci runs composite, Node and Docker
// actions, from GitHub or from the repository. It returns the secrets
// the step names, for the job's secrets:.
func (c *converter) uses(where string, job *config.Job, s *Step, outer scope) []string {
	ref, err := actions.ParseRef(s.Uses)
	if err != nil {
		c.unconverted(where, job, s, err.Error(), docActions)
		return nil
	}
	var secrets []string
	with := map[string]string{}
	for _, key := range slices.Sorted(maps.Keys(s.With)) {
		value := s.With[key]
		if v := strings.TrimSpace(value); v == "${{ secrets.GITHUB_TOKEN }}" || v == "${{ github.token }}" {
			c.add(Mapped, where+" with."+key, "left out", "heroci has no GitHub token made for each run, so the action uses its default; "+
				"to give it one, `hero secrets set GITHUB_TOKEN` and add "+key+": ${{ secrets.GITHUB_TOKEN }} back", docActions)
			continue
		}
		value, used := c.actionValue(where+" with."+key, value)
		with[key] = value
		secrets = append(secrets, used...)
	}
	env := map[string]string{}
	for _, key := range slices.Sorted(maps.Keys(s.Env)) {
		if !envName.MatchString(key) || strings.HasPrefix(key, "HERO_") {
			c.add(Manual, where+" env."+key, "not converted", "heroci reserves HERO_ names and needs plain variable names", docOther)
			continue
		}
		value, used := c.actionValue(where+" env."+key, s.Env[key])
		env[key] = value
		secrets = append(secrets, used...)
	}
	// Actions do not get the job's secrets, as on GitHub, except those
	// the workflow or job put in env:.
	for _, name := range outer.secrets {
		if _, ok := env[name]; !ok {
			env[name] = "${{ secrets." + name + " }}"
		}
	}
	if len(outer.exports) > 0 {
		c.add(Manual, where+" env", "variables set from expressions not given",
			"the workflow's or job's env: values with ${{ }} are set by the shell in run: steps; set the ones this action needs in its env:", docActions)
	}
	job.Steps = append(job.Steps, &config.Step{
		ID:           c.stepID(where, s.ID),
		Name:         s.Name,
		Uses:         s.Uses,
		With:         nilIfEmpty(with),
		Env:          nilIfEmpty(env),
		If:           c.condition(where+" if", s.If, ""),
		Timeout:      c.minutes(where+" timeout-minutes", s.TimeoutMinutes),
		AllowFailure: c.flag(where+" continue-on-error", s.ContinueOnErr),
	})
	how := "heroci runs composite, Node and Docker actions"
	if ref.Owner != "" && !fullSHA.MatchString(ref.Version) {
		how += "; it runs the commit " + ref.Version + " names when the job runs: pin it to a commit SHA to run the same code every time"
	}
	c.add(Converted, where, "uses: "+s.Uses, how, docActions)
	if job.Container != nil && ref.Image == "" {
		c.add(Mapped, where+" container", "runs in "+job.Container.Image,
			"the action runs in the job's container: a Node action needs node in that image (GitHub's runners have it)", docActions)
	}
	return secrets
}

// actionValue checks the expressions of an action's input, which heroci
// evaluates as GitHub does, and returns the value and the secrets it uses.
func (c *converter) actionValue(where, value string) (string, []string) {
	value = eventInput.ReplaceAllStringFunc(value, func(m string) string {
		return "inputs." + inputName(eventInput.FindStringSubmatch(m)[1])
	})
	var secrets []string
	for _, m := range actionExpr.FindAllStringSubmatch(value, -1) {
		if missing := missingValue.FindString(m[1]); missing != "" {
			c.add(Manual, where, "uses "+missing, "heroci has no such value; the step fails until you replace it", docExpressions)
		}
		for _, s := range secretUse.FindAllStringSubmatch(m[1], -1) {
			secrets = append(secrets, s[1])
		}
	}
	return value, secrets
}

// stepID keeps a step's id, for steps.<id>.outputs.
func (c *converter) stepID(where, id string) string {
	if id == "" || stepID.MatchString(id) {
		return id
	}
	c.add(Manual, where+" id", "not kept", "hero.yml step ids use letters, digits, '-' and '_'", docOther)
	return ""
}

func nilIfEmpty(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}
