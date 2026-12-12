package print_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestElementRangesGeneratedGo checks the ranges of the values that actions build inside map, filter
// and fold lambdas in generated Go parsers, in the forms that EachMode picks, against the ranges that
// spec/language/actions.md gives them, and the typed values, whose structs have ranges, against those
// of the node parsers.
func TestElementRangesGeneratedGo(t *testing.T) {
	t.Parallel()
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := codegentest.ElementRangeCases()
	codegentest.EachMode(t, func(t *testing.T) {
		for _, m := range codegentest.GeneratedRangeMismatches(t, goBin, cases, common.GenOptions{}) {
			t.Error(m)
		}
		codegentest.GeneratedTypesCorpus(t, goBin, codegentest.RangeCases(cases), common.GenOptions{}, 1)
	})
}

// TestOperatorRangesGeneratedGo checks the ranges of the applications of the operators of an
// Operators Rule in generated Go parsers, in the forms that EachMode picks, against the ranges that
// spec/language/operators-rule.md gives them, and the typed values against those of the node parsers.
func TestOperatorRangesGeneratedGo(t *testing.T) {
	t.Parallel()
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := codegentest.OperatorRangeCases()
	codegentest.EachMode(t, func(t *testing.T) {
		for _, m := range codegentest.GeneratedRangeMismatches(t, goBin, cases, common.GenOptions{}) {
			t.Error(m)
		}
		codegentest.GeneratedTypesCorpus(t, goBin, codegentest.RangeCases(cases), common.GenOptions{}, 1)
	})
}
