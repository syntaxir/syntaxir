package parser

import (
	"syntaxir.dev/sxir/internal/frontend/parser/sxirparser/types"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// ExprPrefix is the rule header that ParseExpr puts before an expression: the
// columns of the positions of the expression are those of src plus its length.
const ExprPrefix = "rule e = "

// ParseExpr parses a single parser expression with Parse, as the body of a rule.
func ParseExpr(src string) (ast.Expr, error) {
	g, err := Parse(ExprPrefix + src)
	if err != nil {
		return nil, err
	}
	return g.File.Decls[0].(*ast.RuleDef).Expr, nil
}

// FromPartialSourceTree builds the grammar of a source with syntax errors from
// the tree that the generated parser recovers from it, as ParsePartial
// returns it: the declarations that are complete. A declaration that holds an
// error (a recovered span, or a missing part) is left out, as is a package
// clause with an error, so a definition with an error in the middle is
// missing. The errors returned are those of the checks that the grammar does
// not make, in the declarations kept; the syntax errors are the caller's, in
// the form of SourceErrors. root must come from a parse of src with the
// default position unit.
func FromPartialSourceTree(src string, root *types.File) (*ast.Grammar, ErrorList) {
	return lexSource(src).fromPartialSourceTree(root)
}

// Tokenize splits src into tokens, including comments, in source order. Characters that do not
// start a token are skipped, so Tokenize never fails; Parse reports them.
func Tokenize(src string) []Token {
	tokens, _ := tokenizeContext(nil, src)
	return tokens
}
