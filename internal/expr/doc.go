// Package expr is the small, safe expression language used by `if:` in hero.yml.
//
// It is deliberately tiny so it is easy to read, easy to document and cannot
// run code:
//
//	branch == 'main' && event != 'pull_request'
//	failure() || matrix.os == 'linux'
//	!(branch == 'dev')
//
// Values are strings or booleans. The operators are ==, !=, &&, ||, ! and
// parentheses. Names (branch, matrix.os, ...) and functions (success(), ...)
// are supplied by the caller in an Env; an unknown name is an error rather
// than an empty string, so typos are caught.
//
// Grammar, lowest precedence first:
//
//	or      = and { "||" and }
//	and     = unary { "&&" unary }
//	unary   = "!" unary | compare
//	compare = primary [ ("==" | "!=") primary ]
//	primary = "(" or ")" | string | "true" | "false" | name | name "(" ")"
package expr
