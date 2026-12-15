package expr

import "fmt"

// parser is a recursive-descent parser: one method per grammar rule in doc.go.
type parser struct {
	tokens []token
	pos    int
}

func (p *parser) peek() token { return p.tokens[p.pos] }

func (p *parser) next() token {
	t := p.tokens[p.pos]
	if t.kind != tokEOF {
		p.pos++
	}
	return t
}

func (p *parser) parseOr() (node, error) {
	return p.parseChain(tokOr, p.parseAnd)
}

func (p *parser) parseAnd() (node, error) {
	return p.parseChain(tokAnd, p.parseUnary)
}

// parseChain parses "operand { op operand }", grouping from the left.
func (p *parser) parseChain(op tokenKind, operand func() (node, error)) (node, error) {
	left, err := operand()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == op {
		p.next()
		right, err := operand()
		if err != nil {
			return nil, err
		}
		left = binary{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseUnary() (node, error) {
	if p.peek().kind == tokNot {
		p.next()
		operand, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return not{operand}, nil
	}
	return p.parseCompare()
}

func (p *parser) parseCompare() (node, error) {
	left, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	if op := p.peek().kind; op == tokEq || op == tokNotEq {
		p.next()
		right, err := p.parsePrimary()
		if err != nil {
			return nil, err
		}
		return binary{op: op, left: left, right: right}, nil
	}
	return left, nil
}

func (p *parser) parsePrimary() (node, error) {
	t := p.next()
	switch t.kind {
	case tokLParen:
		inner, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if p.next().kind != tokRParen {
			return nil, fmt.Errorf("missing ')' for '(' at column %d", t.pos+1)
		}
		return inner, nil
	case tokString:
		return literal{t.text}, nil
	case tokName:
		return p.nameOrCall(t), nil
	case tokEOF:
		return nil, fmt.Errorf("expression ends too early")
	default:
		return nil, fmt.Errorf("unexpected %q at column %d", t.text, t.pos+1)
	}
}

func (p *parser) nameOrCall(t token) node {
	switch {
	case t.text == "true":
		return literal{true}
	case t.text == "false":
		return literal{false}
	case p.peek().kind == tokLParen && p.tokens[p.pos+1].kind == tokRParen:
		p.next()
		p.next()
		return call{t.text}
	default:
		return variable{t.text}
	}
}
