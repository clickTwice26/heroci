package expr

import (
	"fmt"
	"strings"
)

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokName
	tokString
	tokLParen
	tokRParen
	tokNot
	tokAnd
	tokOr
	tokEq
	tokNotEq
)

type token struct {
	kind tokenKind
	text string // the name, or the unquoted string
	pos  int    // byte offset, for error messages
}

// operator is the spelling of an operator and its token kind.
type operator struct {
	text string
	kind tokenKind
}

// operators lists every operator. Two-character operators come first so
// "!=" is not read as "!" followed by "=".
var operators = []operator{
	{"&&", tokAnd}, {"||", tokOr}, {"==", tokEq}, {"!=", tokNotEq},
	{"(", tokLParen}, {")", tokRParen}, {"!", tokNot},
}

// lex splits src into tokens.
func lex(src string) ([]token, error) {
	var tokens []token
	for pos := 0; pos < len(src); {
		ch := src[pos]
		switch {
		case ch == ' ' || ch == '\t' || ch == '\n':
			pos++
		case ch == '\'':
			end := strings.IndexByte(src[pos+1:], '\'')
			if end < 0 {
				return nil, fmt.Errorf("unterminated string starting at column %d", pos+1)
			}
			tokens = append(tokens, token{tokString, src[pos+1 : pos+1+end], pos})
			pos += end + 2
		case isNameStart(ch):
			end := pos + 1
			for end < len(src) && isNamePart(src[end]) {
				end++
			}
			tokens = append(tokens, token{tokName, src[pos:end], pos})
			pos = end
		default:
			op, ok := operatorAt(src, pos)
			if !ok {
				return nil, fmt.Errorf("unexpected %q at column %d", ch, pos+1)
			}
			tokens = append(tokens, token{op.kind, op.text, pos})
			pos += len(op.text)
		}
	}
	return append(tokens, token{kind: tokEOF, pos: len(src)}), nil
}

func operatorAt(src string, pos int) (operator, bool) {
	for _, op := range operators {
		if strings.HasPrefix(src[pos:], op.text) {
			return op, true
		}
	}
	return operator{}, false
}

func isNameStart(ch byte) bool {
	return ch == '_' || ('a' <= ch && ch <= 'z') || ('A' <= ch && ch <= 'Z')
}

// isNamePart allows dots (matrix.os) and dashes (matrix keys may contain them).
func isNamePart(ch byte) bool {
	return isNameStart(ch) || ('0' <= ch && ch <= '9') || ch == '.' || ch == '-'
}
