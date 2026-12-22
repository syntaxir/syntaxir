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
// controls, in the batch parse of a parser with Documents and in the typed parse without limit
// controls (ParseValue), for each grammar of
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
		{Types: true, TypedOnly: true, NoLimitControls: true},
		{Types: true, TypedOnly: true, NoLimitControls: true, NoOpt: noGuards},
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
			if runs[6] != runs[7] {
				t.Errorf("the typed parser with guards differs from the one without them\n with    %s\n without %s", runs[6], runs[7])
			}
			bare := codegentest.NestingUnits.ReplaceAllString(want, "")
			for k, v := range variants {
				if v.TypedOnly {
					// A typed value is not the engine's node: the typed parsers compare by outcome.
					got := codegentest.NestingUnits.ReplaceAllString(codegentest.NestingOutcome(runs[k]), "")
					if w := codegentest.NestingUnits.ReplaceAllString(codegentest.NestingOutcome(want), ""); got != w {
						t.Errorf("variant %+v differs in outcome from the engine without guards\n got  %s\n want %s", v, got, w)
					}
					continue
				}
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

// TestSkipStoresAtTheNestingLimitStream checks TestSkipStoresAtTheNestingLimitGenerated's skip in the
// stream parse (ParseStream) of codegentest.SkipStoreStreamSrc, with and without limit controls: it
// parses as the stream parse without guards does, and its outcome is that of the batch parse without
// guards, which succeeds on x((((y; under the depth limit 6.
func TestSkipStoresAtTheNestingLimitStream(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	noGuards := []string{corepass.PassGuards}
	variants := []common.GenOptions{
		{NoOpt: noGuards},
		{Stream: true, NoOpt: noGuards},
		{Stream: true},
		{Stream: true, NoLimitControls: true, NoOpt: noGuards},
		{Stream: true, NoLimitControls: true},
	}
	runs := codegentest.GeneratedNestingRuns(t, goBin, codegentest.SkipStoreStreamSrc, variants, []int{5, 6, 7}, codegentest.SkipStoreStreamInputs)
	if runs[2] != runs[1] {
		t.Errorf("the stream parse with guards differs from the one without them, units included\n with    %s\n without %s", runs[2], runs[1])
	}
	if runs[4] != runs[3] {
		t.Errorf("the stream parse without limit controls differs with guards from the one without them\n with    %s\n without %s", runs[4], runs[3])
	}
	want := codegentest.NestingUnits.ReplaceAllString(codegentest.NestingOutcome(runs[0]), "")
	for k := 1; k < len(variants); k++ {
		if got := codegentest.NestingUnits.ReplaceAllString(codegentest.NestingOutcome(runs[k]), ""); got != want {
			t.Errorf("variant %+v differs in outcome from the batch parse without guards\n got  %s\n want %s", variants[k], got, want)
		}
	}
	for _, line := range strings.Split(runs[0], "\n") {
		if strings.HasPrefix(line, `6 "x((((y;" `) && strings.Contains(line, `"err"`) {
			t.Errorf("the stored failure does not decide the parse under the limit 6: %s", line)
		}
	}
	if !strings.Contains(runs[0], "nesting too deep") {
		t.Errorf("no input reaches the nesting limit:\n%s", runs[0])
	}
}
