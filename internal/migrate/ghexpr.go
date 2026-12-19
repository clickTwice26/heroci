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
		"github.ref_name":   "HERO_BRANCH",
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

func isFunctionCall(tokens []ghToken, i int) bool {
	return i+2 < len(tokens) && tokens[i+1].text == "(" && tokens[i+2].text == ")" && !tokens[i].isString
}

// comparison translates a context name at tokens[i]. github.ref and
// github.event_name change their values too (refs/heads/main becomes
// main, workflow_dispatch becomes manual), so they must be compared with
// a string: `name == 'value'`. skip is how many more tokens were used.
func comparison(tokens []ghToken, i int) (text string, skip int, err error) {
	name := tokens[i].text
	if name == "github.ref" || name == "github.event_name" {
		if i+2 >= len(tokens) || (tokens[i+1].text != "==" && tokens[i+1].text != "!=") || !tokens[i+2].isString {
			return "", 0, fmt.Errorf("%s must be compared with a string", name)
		}
		value, err := contextValue(name, tokens[i+2].text)
		if err != nil {
			return "", 0, err
		}
		return contextName(name) + " " + tokens[i+1].text + " " + quoteExpr(value), 2, nil
	}
	if name == "==" || name == "!=" {
		return name, 0, nil
	}
	if renamed := contextName(name); renamed != "" {
		return renamed, 0, nil
	}
	return "", 0, fmt.Errorf("heroci's conditions cannot use %q", name)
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
