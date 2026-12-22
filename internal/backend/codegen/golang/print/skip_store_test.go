package print_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// TestSkipStoresAtTheNestingLimitGenerated checks that the skip of a guard leaves the memo and the
// nesting as the evaluation of the alternative does in every generated Go parser, with or without limit
// controls and in the batch parse of a parser with Documents, for each grammar of
// codegentest.NestingCases: the stored failure of a call that the skip passes over answers a later call
// without nesting, and a skip whose calls the nesting limit does not allow is refused, so the parsers
// parse and recognize as the engine's build without guards does under each depth limit, and the parsers
// with limit controls outside Documents count its units, with guards and without them. The input that the stored failure of
// codegentest.SkipStoreSrc decides succeeds under the limit 5.
func TestSkipStoresAtTheNestingLimitGenerated(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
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
			runs := codegentest.GeneratedNestingRuns(t, goBin, c.Src, variants, c.Limits, c.Inputs)
			if runs[1] != runs[0] {
				t.Errorf("the parser with guards differs from the parser without them, units included\n with    %s\n without %s", runs[1], runs[0])
			}
			bare := codegentest.NestingUnits.ReplaceAllString(want, "")
			for k, v := range variants {
				// A parser without limit controls counts no units, and a Document's batch parse counts what
				// it evaluates, which its memo may change; the others count the units of the engine.
				got, w := runs[k], want
				if v.NoLimitControls || v.Document {
					got, w = codegentest.NestingUnits.ReplaceAllString(got, ""), bare
				}
				if got != w {
					t.Errorf("variant %+v differs from the engine without guards\n got  %s\n want %s", v, got, w)
				}
			}
			if c.Src == codegentest.SkipStoreSrc {
				for _, line := range strings.Split(want, "\n") {
					if strings.HasPrefix(line, `5 "x((((y" `) && strings.Contains(line, `"err"`) {
						t.Errorf("the stored failure does not decide the parse under the limit 5: %s", line)
					}
				}
			}
			if !strings.Contains(want, "nesting too deep") {
				t.Errorf("no input reaches the nesting limit:\n%s", want)
			}
		})
	}
}
