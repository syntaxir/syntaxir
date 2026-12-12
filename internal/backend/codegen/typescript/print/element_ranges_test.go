package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestElementRangesGeneratedTypeScript checks the ranges of the values that actions build inside map,
// filter and fold lambdas in generated TypeScript parsers against the ranges that
// spec/language/actions.md gives them.
func TestElementRangesGeneratedTypeScript(t *testing.T) {
	t.Parallel()
	for _, m := range codegentest.TSRangeMismatches(t, codegentest.ElementRangeCases(), common.GenOptions{}) {
		t.Error(m)
	}
}

// TestOperatorRangesGeneratedTypeScript checks the ranges of the applications of the operators of an
// Operators Rule in generated TypeScript parsers against the ranges that spec/language/operators-rule.md
// gives them.
func TestOperatorRangesGeneratedTypeScript(t *testing.T) {
	t.Parallel()
	for _, m := range codegentest.TSRangeMismatches(t, codegentest.OperatorRangeCases(), common.GenOptions{}) {
		t.Error(m)
	}
}
