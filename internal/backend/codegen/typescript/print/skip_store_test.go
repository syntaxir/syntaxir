package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestSkipStoresAtTheNestingLimitTS is TestSkipStoresAtTheNestingLimitGenerated for the generated
// TypeScript parsers: for each grammar of codegentest.NestingCases, the skip of a guard leaves the memo
// and the nesting as the evaluation of the alternative does, with or without limit controls and in the
// batch parse of a parser with Documents, so the parsers parse and recognize as the engine's build
// without guards does, a limit that the parser throws standing for the error that the engine returns,
// and the parsers with limit controls outside Documents count its units, with guards and without them.
func TestSkipStoresAtTheNestingLimitTS(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	noGuards := []string{corepass.PassGuards}
	variants := []common.GenOptions{
		{NoOpt: noGuards},
		{},
		{NoLimitControls: true},
		{NoLimitControls: true, NoOpt: noGuards},
		{NoLimitControls: true, Document: true},
		{Document: true},
	}
	off, err := pass.Settings{}.With(corepass.PassGuards, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range codegentest.NestingCases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			want := enginetest.NestingRuns(t, c, off, engine.Closure, true)
			runs := codegentest.TSNestingRuns(t, node, c.Src, variants, c.Limits, c.Inputs)
			if runs[1] != runs[0] {
				t.Errorf("the parser with guards differs from the parser without them, units included\n with    %s\n without %s", runs[1], runs[0])
			}
			bare := codegentest.NestingUnits.ReplaceAllString(want, "")
			for k, v := range variants {
				// A parser without limit controls counts no units, and a Document's batch parse counts what
				// it evaluates, which its memo may change; the others count the units of the engine.
				got, w := strings.ReplaceAll(runs[k], `{"err":"thrown: `, `{"err":"`), want
				if v.NoLimitControls || v.Document {
					got, w = codegentest.NestingUnits.ReplaceAllString(got, ""), bare
				}
				if got != w {
					t.Errorf("variant %+v differs from the engine without guards\n got  %s\n want %s", v, got, w)
				}
			}
		})
	}
}
