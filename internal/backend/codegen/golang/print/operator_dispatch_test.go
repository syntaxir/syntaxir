package print_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	gobackend "syntaxir.dev/sxir/internal/backend/codegen/golang"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestOperatorDispatchUnits compares the generated Go parsers, Node and typed, and their recognizers
// with the engine of the default settings on the grammars at the edges of a dispatch table
// (codegentest.OperatorDispatchCases) and on the Operators Rules of design record 087
// (codegentest.OperatorCases), generated with the setting operator-dispatch on and off: results,
// expectations and compute units. The parsers that print the functions of each Operators Rule and
// those that read its table through the library (the setting go-static-operators off) both take the
// tables.
func TestOperatorDispatchUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := append(codegentest.OperatorDispatchCases(), codegentest.OperatorCases()...)
	for _, v := range []struct {
		name string
		opts common.GenOptions
	}{
		{"on", common.GenOptions{}},
		{"off", common.GenOptions{NoOpt: []string{corepass.PassOperatorDispatch}}},
		{"library loop on", common.GenOptions{NoOpt: []string{gobackend.StaticOperators}}},
		{"library loop off", common.GenOptions{NoOpt: []string{gobackend.StaticOperators, corepass.PassOperatorDispatch}}},
	} {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, v.opts, nil) {
				t.Error(m)
			}
		})
	}
}
