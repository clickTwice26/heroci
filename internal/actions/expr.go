package actions

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Contexts are the values ${{ }} can read: inputs, env, github, runner,
// steps, ... Values are nil, bool, float64, string, map[string]any and
// []any, as JSON decodes them.
type Contexts map[string]any

// Funcs are the functions an expression may call besides the built-in
// ones (contains, startsWith, endsWith, format, join, toJSON, fromJSON):
// success(), failure(), always(), cancelled(), hashFiles(...).
type Funcs map[string]func(args []any) (any, error)

// interpolation matches ${{ ... }}. GitHub's expressions hold no "}}".
var interpolation = regexp.MustCompile(`\$\{\{(.*?)\}\}`)

// Interpolate replaces each ${{ expression }} in s with its value as text.
func Interpolate(s string, ctx Contexts, funcs Funcs) (string, error) {
	var firstErr error
	out := interpolation.ReplaceAllStringFunc(s, func(m string) string {
		v, err := Eval(interpolation.FindStringSubmatch(m)[1], ctx, funcs)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", strings.TrimSpace(m), err)
			}
			return m
		}
		return text(v)
	})
	return out, firstErr
}

// Condition evaluates an if:, written with or without ${{ }}. An empty
// condition is success(), as on GitHub.
func Condition(s string, ctx Contexts, funcs Funcs) (bool, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		s = "success()"
	}
	if inner, ok := strings.CutPrefix(s, "${{"); ok && strings.HasSuffix(inner, "}}") && !strings.Contains(inner, "${{") {
		s = strings.TrimSuffix(inner, "}}")
	}
	v, err := Eval(s, ctx, funcs)
	return truthy(v), err
}

// Eval evaluates one expression.
func Eval(src string, ctx Contexts, funcs Funcs) (any, error) {
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks, ctx: ctx, funcs: funcs}
	v, err := p.or()
	if err == nil && p.pos < len(p.toks) {
		err = fmt.Errorf("unexpected %q", p.toks[p.pos].text)
	}
	return v, err
}

type tokKind int

const (
	tName tokKind = iota
	tString
	tNumber
	tOp
)

type token struct {
	kind tokKind
	text string
}

var tokenRe = regexp.MustCompile(`^(?:'(?:[^']|'')*'|[0-9]+(?:\.[0-9]+)?|==|!=|<=|>=|&&|\|\||[!<>()\[\],.*]|[A-Za-z_][A-Za-z0-9_-]*)`)

func lex(s string) ([]token, error) {
	var toks []token
	for s = strings.TrimSpace(s); s != ""; s = strings.TrimSpace(s) {
		m := tokenRe.FindString(s)
		if m == "" {
			return nil, fmt.Errorf("cannot read %q", s)
		}
		s = s[len(m):]
		switch c := m[0]; {
		case c == '\'':
			toks = append(toks, token{tString, strings.ReplaceAll(m[1:len(m)-1], "''", "'")})
		case c >= '0' && c <= '9':
			toks = append(toks, token{tNumber, m})
		case c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z':
			toks = append(toks, token{tName, m})
		default:
			toks = append(toks, token{tOp, m})
		}
	}
	return toks, nil
}

// parser evaluates while it parses: expressions are short and run once.
// Both sides of && and || are evaluated; neither has side effects.
type parser struct {
	toks  []token
	pos   int
	ctx   Contexts
	funcs Funcs
}

func (p *parser) peek(op string) bool {
	return p.pos < len(p.toks) && p.toks[p.pos].kind == tOp && p.toks[p.pos].text == op
}

func (p *parser) expect(op string) error {
	if !p.peek(op) {
		return fmt.Errorf("expected %q", op)
	}
	p.pos++
	return nil
}

// or and and return one of their operands, as on GitHub, so
// `inputs.token || github.token` is a string.
func (p *parser) or() (any, error) {
	left, err := p.and()
	for err == nil && p.peek("||") {
		p.pos++
		var right any
		if right, err = p.and(); !truthy(left) {
			left = right
		}
	}
	return left, err
}

func (p *parser) and() (any, error) {
	left, err := p.compare()
	for err == nil && p.peek("&&") {
		p.pos++
		var right any
		if right, err = p.compare(); truthy(left) {
			left = right
		}
	}
	return left, err
}

func (p *parser) compare() (any, error) {
	left, err := p.unary()
	for err == nil && p.pos < len(p.toks) && slices.Contains([]string{"==", "!=", "<", "<=", ">", ">="}, p.toks[p.pos].text) {
		op := p.toks[p.pos].text
		p.pos++
		var right any
		if right, err = p.unary(); err == nil {
			left = compareValues(op, left, right)
		}
	}
	return left, err
}

func (p *parser) unary() (any, error) {
	if p.peek("!") {
		p.pos++
		v, err := p.unary()
		return !truthy(v), err
	}
	return p.postfix()
}

// postfix reads a primary value and its .property and [index] accesses.
func (p *parser) postfix() (any, error) {
	v, err := p.primary()
	for err == nil {
		switch {
		case p.peek("."):
			p.pos++
			if p.pos >= len(p.toks) || (p.toks[p.pos].kind != tName && !p.peek("*")) {
				return nil, fmt.Errorf("expected a name after '.'")
			}
			if p.peek("*") {
				return nil, fmt.Errorf("object filters (.*) are not supported")
			}
			v = property(v, p.toks[p.pos].text)
			p.pos++
		case p.peek("["):
			p.pos++
			var key any
			if key, err = p.or(); err == nil {
				err = p.expect("]")
				v = index(v, key)
			}
		default:
			return v, nil
		}
	}
	return v, err
}

func (p *parser) primary() (any, error) {
	if p.pos >= len(p.toks) {
		return nil, fmt.Errorf("unexpected end")
	}
	t := p.toks[p.pos]
	p.pos++
	switch {
	case t.kind == tString:
		return t.text, nil
	case t.kind == tNumber:
		return strconv.ParseFloat(t.text, 64)
	case t.kind == tOp && t.text == "(":
		v, err := p.or()
		if err == nil {
			err = p.expect(")")
		}
		return v, err
	case t.kind == tName && p.peek("("):
		return p.call(t.text)
	case t.kind == tName:
		switch t.text {
		case "true":
			return true, nil
		case "false":
			return false, nil
		case "null":
			return nil, nil
		}
		v, ok := p.ctx[t.text]
		if !ok {
			return nil, fmt.Errorf("unknown context %q", t.text)
		}
		return v, nil
	}
	return nil, fmt.Errorf("unexpected %q", t.text)
}

func (p *parser) call(name string) (any, error) {
	p.pos++ // (
	var args []any
	for !p.peek(")") {
		v, err := p.or()
		if err != nil {
			return nil, err
		}
		args = append(args, v)
		if !p.peek(",") {
			break
		}
		p.pos++
	}
	if err := p.expect(")"); err != nil {
		return nil, err
	}
	if f, ok := p.funcs[name]; ok {
		return f(args)
	}
	return builtin(name, args)
}

func builtin(name string, args []any) (any, error) {
	given := name
	name = strings.ToLower(name)
	need := func(n int) error {
		if len(args) < n {
			return fmt.Errorf("%s() needs %d arguments", name, n)
		}
		return nil
	}
	switch name {
	case "contains":
		if err := need(2); err != nil {
			return nil, err
		}
		if list, ok := args[0].([]any); ok {
			return slices.ContainsFunc(list, func(v any) bool { return compareValues("==", v, args[1]) == true }), nil
		}
		return strings.Contains(strings.ToLower(text(args[0])), strings.ToLower(text(args[1]))), nil
	case "startswith", "endswith":
		if err := need(2); err != nil {
			return nil, err
		}
		s, prefix := strings.ToLower(text(args[0])), strings.ToLower(text(args[1]))
		if name == "startswith" {
			return strings.HasPrefix(s, prefix), nil
		}
		return strings.HasSuffix(s, prefix), nil
	case "format":
		if err := need(1); err != nil {
			return nil, err
		}
		return format(text(args[0]), args[1:])
	case "join":
		if err := need(1); err != nil {
			return nil, err
		}
		sep := ","
		if len(args) > 1 {
			sep = text(args[1])
		}
		list, ok := args[0].([]any)
		if !ok {
			return text(args[0]), nil
		}
		parts := make([]string, len(list))
		for i, v := range list {
			parts[i] = text(v)
		}
		return strings.Join(parts, sep), nil
	case "tojson":
		if err := need(1); err != nil {
			return nil, err
		}
		data, err := json.MarshalIndent(args[0], "", "  ")
		return string(data), err
	case "fromjson":
		if err := need(1); err != nil {
			return nil, err
		}
		var v any
		err := json.Unmarshal([]byte(text(args[0])), &v)
		return v, err
	}
	return nil, fmt.Errorf("%s() is not supported", given)
}

// format replaces {N} with the Nth argument; {{ and }} are literal braces.
func format(f string, args []any) (string, error) {
	var b strings.Builder
	for i := 0; i < len(f); i++ {
		switch {
		case strings.HasPrefix(f[i:], "{{"), strings.HasPrefix(f[i:], "}}"):
			b.WriteByte(f[i])
			i++
		case f[i] == '{':
			end := strings.IndexByte(f[i:], '}')
			if end < 0 {
				return "", fmt.Errorf("format: unclosed {")
			}
			n, err := strconv.Atoi(f[i+1 : i+end])
			if err != nil || n < 0 || n >= len(args) {
				return "", fmt.Errorf("format: no argument %s", f[i:i+end+1])
			}
			b.WriteString(text(args[n]))
			i += end
		default:
			b.WriteByte(f[i])
		}
	}
	return b.String(), nil
}

func property(v any, name string) any {
	if m, ok := v.(map[string]any); ok {
		if got, ok := m[name]; ok {
			return got
		}
		for k, got := range m { // GitHub's property names ignore case
			if strings.EqualFold(k, name) {
				return got
			}
		}
	}
	return nil
}

func index(v, key any) any {
	if list, ok := v.([]any); ok {
		if f, ok := key.(float64); ok && f >= 0 && int(f) < len(list) {
			return list[int(f)]
		}
		return nil
	}
	return property(v, text(key))
}

// truthy is GitHub's falsy set: false, 0, "", null.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0 && !math.IsNaN(x)
	case string:
		return x != ""
	}
	return true
}

// compareValues compares as GitHub does: strings ignoring case, other
// mixes of types as numbers.
func compareValues(op string, a, b any) any {
	as, aStr := a.(string)
	bs, bStr := b.(string)
	var c int
	switch {
	case aStr && bStr:
		c = strings.Compare(strings.ToLower(as), strings.ToLower(bs))
	default:
		x, y := number(a), number(b)
		if math.IsNaN(x) || math.IsNaN(y) {
			return op == "!="
		}
		c = cmpFloat(x, y)
	}
	switch op {
	case "==":
		return c == 0
	case "!=":
		return c != 0
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	}
	return c >= 0
}

func cmpFloat(x, y float64) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

func number(v any) float64 {
	switch x := v.(type) {
	case nil:
		return 0
	case bool:
		if x {
			return 1
		}
		return 0
	case float64:
		return x
	case string:
		if strings.TrimSpace(x) == "" {
			return 0
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return math.NaN()
		}
		return f
	}
	return math.NaN()
}

// text is a value as ${{ }} writes it.
func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	data, _ := json.MarshalIndent(v, "", "  ")
	return string(data)
}
