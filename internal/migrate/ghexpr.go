package migrate

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/clickTwice26/heroci/internal/expr"
	"github.com/clickTwice26/heroci/internal/pipeline"
)

// interpolation matches ${{ ... }} in a value.
var interpolation = regexp.MustCompile(`\$\{\{\s*(.*?)\s*\}\}`)

// shellVars translates ${{ ... }} in a run script or a value into shell
// variables. It returns the new text, the secrets it uses, and the
// expressions it could not translate, which stay as they were.
func shellVars(s string) (out string, secrets, unknown []string) {
	out = interpolation.ReplaceAllStringFunc(s, func(m string) string {
		ref := interpolation.FindStringSubmatch(m)[1]
		name, secret, ok := shellVar(ref)
		if !ok {
			unknown = append(unknown, m)
			return m
		}
		if secret {
			secrets = append(secrets, name)
		}
		return "${" + name + "}"
	})
	return out, secrets, unknown
}

// shellVar returns the variable a GitHub context reference becomes, and
// whether it is a secret.
func shellVar(ref string) (name string, secret, ok bool) {
	fixed := map[string]string{
		"github.sha":        "HERO_SHA",
		"github.ref_name":   "HERO_REF",
		"github.event_name": "HERO_EVENT",
		"github.workspace":  "HERO_WORKSPACE",
		"github.job":        "HERO_JOB",
	}
	if name, ok := fixed[ref]; ok {
		return name, false, true
	}
	if input, ok := strings.CutPrefix(ref, "github.event.inputs."); ok && isIdent(input) {
		return pipeline.InputEnvName(inputName(input)), false, true
	}
	if job, output, ok := needOutput(ref); ok {
		return pipeline.NeedOutputEnv(job, output), false, true
	}
	if step, output, ok := stepOutput(ref); ok {
		return pipeline.StepOutputEnv(step, output), false, true
	}
	prefix, rest, _ := strings.Cut(ref, ".")
	if !isIdent(rest) {
		return "", false, false
	}
	switch prefix {
	case "matrix":
		return pipeline.EnvName(rest), false, true
	case "inputs":
		return pipeline.InputEnvName(inputName(rest)), false, true
	case "env":
		return rest, false, true
	case "secrets":
		// GITHUB_TOKEN is made by GitHub for each run; heroci has no
		// such secret.
		return rest, true, rest != "GITHUB_TOKEN"
	}
	return "", false, false
}

// needOutput reads needs.<job>.outputs.<name>. heroci uses the same
// name, for the job of the same name (jobs keep their names unless
// renamed, which the report says).
func needOutput(ref string) (job, output string, ok bool) {
	rest, ok := strings.CutPrefix(ref, "needs.")
	if !ok {
		return "", "", false
	}
	job, output, ok = strings.Cut(rest, ".outputs.")
	return job, output, ok && isIdent(job) && isIdent(output)
}

// stepOutput reads steps.<id>.outputs.<name>, which heroci has too, for
// steps that keep their id.
func stepOutput(ref string) (step, output string, ok bool) {
	rest, ok := strings.CutPrefix(ref, "steps.")
	if !ok {
		return "", "", false
	}
	step, output, ok = strings.Cut(rest, ".outputs.")
	return step, output, ok && isIdent(step) && isIdent(output)
}

// inputName is a workflow_dispatch input's heroci name: heroci input
// names become environment variables, so "dry-run" becomes "dry_run".
func inputName(name string) string { return strings.ReplaceAll(name, "-", "_") }

var ident = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

func isIdent(s string) bool { return ident.MatchString(s) }

// ghToken is one token of a GitHub expression.
type ghToken struct {
	text     string
	isString bool // a 'quoted' literal; text is the value without quotes
}

// ghTokens matches, in order: a quoted string, an operator or
// parenthesis, a name or number.
var ghTokens = regexp.MustCompile(`'(?:[^']|'')*'|==|!=|&&|\|\||<=|>=|[!()<>,]|[A-Za-z0-9_.*\-\[\]]+`)

// condition translates a GitHub `if:` into heroci's expression language.
// GitHub's language is larger (numbers, contains(), the < operator,
// most contexts); anything beyond heroci's is an error rather than a
// guess.
func condition(gh string) (string, error) {
	gh = strings.TrimSpace(gh)
	if inner, ok := strings.CutPrefix(gh, "${{"); ok {
		gh = strings.TrimSpace(strings.TrimSuffix(inner, "}}"))
	}
	tokens, err := lexCondition(gh)
	if err != nil {
		return "", err
	}
	var out []string
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		switch {
		case t.isString:
			out = append(out, quoteExpr(t.text))
		case t.text == "(" || t.text == ")" || t.text == "!" || t.text == "&&" || t.text == "||":
			out = append(out, t.text)
		case t.text == "true" || t.text == "false":
			out = append(out, t.text)
		case t.text == "startsWith" && refPrefix(tokens, i) != "":
			out = append(out, refPrefix(tokens, i))
			i += 5
		case isFunctionCall(tokens, i):
			if t.text != "success" && t.text != "failure" && t.text != "always" {
				return "", fmt.Errorf("heroci has no %s()", t.text)
			}
			out = append(out, t.text+"()")
			i += 2
		default:
			text, skip, err := comparison(tokens, i)
			if err != nil {
				return "", err
			}
			out = append(out, text)
			i += skip
		}
	}
	result := strings.Join(out, " ")
	result = strings.NewReplacer("( ", "(", " )", ")", "! ", "!").Replace(result)
	if _, err := expr.Compile(result); err != nil {
		return "", err
	}
	return result, nil
}

func lexCondition(s string) ([]ghToken, error) {
	var tokens []ghToken
	rest := strings.TrimSpace(s)
	for rest != "" {
		loc := ghTokens.FindStringIndex(rest)
		if loc == nil || loc[0] != 0 {
			return nil, fmt.Errorf("cannot read %q", rest)
		}
		text := rest[:loc[1]]
		if strings.HasPrefix(text, "'") {
			if strings.Contains(text[1:len(text)-1], "''") {
				return nil, fmt.Errorf("heroci's strings cannot hold a quote: %s", text)
			}
			tokens = append(tokens, ghToken{text: text[1 : len(text)-1], isString: true})
		} else {
			tokens = append(tokens, ghToken{text: text})
		}
		rest = strings.TrimSpace(rest[loc[1]:])
	}
	return tokens, nil
}

// refPrefix translates startsWith(github.ref, 'refs/tags/') to a test
// that the tag is not empty, and the same for refs/heads/ and branch.
// Anything else gives "".
func refPrefix(tokens []ghToken, i int) string {
	if i+5 >= len(tokens) || tokens[i+1].text != "(" || tokens[i+2].text != "github.ref" ||
		tokens[i+3].text != "," || !tokens[i+4].isString || tokens[i+5].text != ")" {
		return ""
	}
	switch tokens[i+4].text {
	case "refs/tags/":
		return "tag != ''"
	case "refs/heads/":
		return "branch != ''"
	}
	return ""
}

func isFunctionCall(tokens []ghToken, i int) bool {
	return i+2 < len(tokens) && tokens[i+1].text == "(" && tokens[i+2].text == ")" && !tokens[i].isString
}

// comparison translates a context name at tokens[i]. github.ref and
// github.event_name change their values too (refs/heads/main becomes
// main, workflow_dispatch becomes manual), so they must be compared with
// a string: `name == 'value'`. skip is how many more tokens were used.
func comparison(tokens []ghToken, i int) (text string, skip int, err error) {
	name := tokens[i].text
	if name == "github.event.workflow_run.conclusion" {
		return conclusion(tokens, i)
	}
	if name == "github.ref" || name == "github.event_name" {
		if i+2 >= len(tokens) || (tokens[i+1].text != "==" && tokens[i+1].text != "!=") || !tokens[i+2].isString {
			return "", 0, fmt.Errorf("%s must be compared with a string", name)
		}
		op := tokens[i+1].text
		if name == "github.ref" {
			if tag, ok := strings.CutPrefix(tokens[i+2].text, "refs/tags/"); ok {
				return "tag " + op + " " + quoteExpr(tag), 2, nil
			}
		}
		value, err := contextValue(name, tokens[i+2].text)
		if err != nil {
			return "", 0, err
		}
		if name == "github.event_name" && value == "push" {
			// A tag push is a push on GitHub, but a run of its own in heroci.
			if op == "==" {
				return "(event == 'push' || event == 'tag')", 2, nil
			}
			return "(event != 'push' && event != 'tag')", 2, nil
		}
		return contextName(name) + " " + op + " " + quoteExpr(value), 2, nil
	}
	if name == "==" || name == "!=" {
		return name, 0, nil
	}
	if renamed := contextName(name); renamed != "" {
		return renamed, 0, nil
	}
	return "", 0, fmt.Errorf("heroci's conditions cannot use %q", name)
}

// conclusion translates a test of the workflow a workflow_run waits for.
// Its jobs are needed jobs in heroci, so success means success() and
// failure means failure().
func conclusion(tokens []ghToken, i int) (string, int, error) {
	if i+2 >= len(tokens) || (tokens[i+1].text != "==" && tokens[i+1].text != "!=") || !tokens[i+2].isString {
		return "", 0, fmt.Errorf("github.event.workflow_run.conclusion must be compared with a string")
	}
	success := tokens[i+2].text == "success"
	if !success && tokens[i+2].text != "failure" {
		return "", 0, fmt.Errorf("heroci tells only success from failure, not %q", tokens[i+2].text)
	}
	if success == (tokens[i+1].text == "==") {
		return "success()", 2, nil
	}
	return "failure()", 2, nil
}

// contextName is the heroci name of a GitHub context, or "".
func contextName(name string) string {
	switch name {
	case "github.ref", "github.ref_name":
		return "branch"
	case "github.event_name":
		return "event"
	case "github.sha":
		return "sha"
	}
	if _, _, ok := needOutput(name); ok {
		return name // the same in heroci
	}
	if _, _, ok := stepOutput(name); ok {
		return name
	}
	prefix, rest, _ := strings.Cut(name, ".")
	if prefix == "matrix" && isIdent(rest) {
		return name
	}
	if prefix == "inputs" && isIdent(rest) {
		return "inputs." + inputName(rest)
	}
	if input, ok := strings.CutPrefix(name, "github.event.inputs."); ok && isIdent(input) {
		return "inputs." + inputName(input)
	}
	return ""
}

// contextValue translates a value compared with github.ref or
// github.event_name.
func contextValue(name, value string) (string, error) {
	if name == "github.ref" {
		branch, ok := strings.CutPrefix(value, "refs/heads/")
		if !ok {
			return "", fmt.Errorf("heroci's conditions only know branches, not %q", value)
		}
		return branch, nil
	}
	switch value {
	case "push", "pull_request", "schedule":
		return value, nil
	case "workflow_dispatch":
		return "manual", nil
	}
	return "", fmt.Errorf("heroci has no %q event", value)
}

func quoteExpr(s string) string { return "'" + s + "'" }
