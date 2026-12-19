package expr

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Env supplies the names and functions an expression may use.
type Env struct {
	Vars  map[string]string
	Funcs map[string]func() bool
	// Optional are prefixes of names that may be missing from Vars: such
	// a name reads as the empty string instead of being an error. Used for
	// outputs, which a job may or may not write.
	Optional []string
}

// Expr is a compiled expression, ready to evaluate many times.
type Expr struct {
	src  string
	root node
}

// Compile parses src. Syntax errors carry errcode.ExpressionSyntax.
func Compile(src string) (*Expr, error) {
	tokens, err := lex(src)
	if err != nil {
		return nil, errcode.Wrap(errcode.ExpressionSyntax, err, "expression %q", src)
	}
	p := &parser{tokens: tokens}
	root, err := p.parseOr()
	if err == nil && p.peek().kind != tokEOF {
		err = fmt.Errorf("unexpected %q at column %d", p.peek().text, p.peek().pos+1)
	}
	if err != nil {
		return nil, errcode.Wrap(errcode.ExpressionSyntax, err, "expression %q", src)
	}
	return &Expr{src: src, root: root}, nil
}

// String returns the source text.
func (e *Expr) String() string { return e.src }

// Eval evaluates the expression to true or false. A string result is true
// when it is not empty. Unknown names carry errcode.ExpressionEval.
func (e *Expr) Eval(env Env) (bool, error) {
	v, err := e.root.eval(env)
	if err != nil {
		return false, errcode.Wrap(errcode.ExpressionEval, err, "expression %q", e.src)
	}
	return truthy(v), nil
}

// A value is either a string or a bool.
type value any

func truthy(v value) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return v.(string) != ""
}

func text(v value) string {
	if b, ok := v.(bool); ok {
		return strconv.FormatBool(b)
	}
	return v.(string)
}

// node is one piece of a parsed expression.
type node interface {
	eval(env Env) (value, error)
}

type literal struct{ v value }

type variable struct{ name string }

type call struct{ name string }

type not struct{ operand node }

type binary struct {
	op          tokenKind // tokAnd, tokOr, tokEq or tokNotEq
	left, right node
}

func (n literal) eval(Env) (value, error) { return n.v, nil }

func (n variable) eval(env Env) (value, error) {
	v, ok := env.Vars[n.name]
	if ok {
		return v, nil
	}
	for _, prefix := range env.Optional {
		if strings.HasPrefix(n.name, prefix) && len(n.name) > len(prefix) {
			return "", nil
		}
	}
	return nil, fmt.Errorf("unknown name %q", n.name)
}

func (n call) eval(env Env) (value, error) {
	fn, ok := env.Funcs[n.name]
	if !ok {
		return nil, fmt.Errorf("unknown function %s()", n.name)
	}
	return fn(), nil
}

func (n not) eval(env Env) (value, error) {
	v, err := n.operand.eval(env)
	if err != nil {
		return nil, err
	}
	return !truthy(v), nil
}

func (n binary) eval(env Env) (value, error) {
	left, err := n.left.eval(env)
	if err != nil {
		return nil, err
	}
	// && and || stop early, like in Go.
	if n.op == tokAnd && !truthy(left) {
		return false, nil
	}
	if n.op == tokOr && truthy(left) {
		return true, nil
	}
	right, err := n.right.eval(env)
	if err != nil {
		return nil, err
	}
	switch n.op {
	case tokEq:
		return text(left) == text(right), nil
	case tokNotEq:
		return text(left) != text(right), nil
	default: // tokAnd, tokOr: the left side did not decide it
		return truthy(right), nil
	}
}
