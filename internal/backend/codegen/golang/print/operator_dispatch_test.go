package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	gobackend "syntaxir.dev/sxir/internal/backend/codegen/golang"
	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// operatorDispatchVariants are the generated Go parsers with the dispatch tables and without them, in
// the form that prints the functions of each Operators Rule and in the form that runs the loop of the
// library.
var operatorDispatchVariants = []struct {
	name string
	opts common.GenOptions
}{
	{"on", common.GenOptions{}},
	{"off", common.GenOptions{NoOpt: []string{corepass.PassOperatorDispatch}}},
	{"shared carry on", withoutNodeSettings},
	{"library loop on", common.GenOptions{NoOpt: []string{gobackend.StaticOperators}}},
	{"library loop off", common.GenOptions{NoOpt: []string{gobackend.StaticOperators, corepass.PassOperatorDispatch}}},
}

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
	goBin := "go"
	cases := append(codegentest.OperatorDispatchCases(), codegentest.OperatorCases()...)
	for _, v := range operatorDispatchVariants {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, v.opts, nil) {
				t.Error(m)
			}
		})
	}
}

// TestOperatorDispatchDemandGo compares where the generated Go parsers demand their input with the
// engine without dispatch tables, on the grammars of codegentest.OperatorDispatchDemandCases and
// codegentest.OperatorDispatchLiteralDemandCases: a reader that fails after each prefix of an input
// ends a reader parse and a stream parse with the same error and number of elements, at every compute
// limit up to the units of the prefix. A row read before an operator that calls a rule would end the
// parse with the reader's error where the units of the call pass the compute limit first.
func TestOperatorDispatchDemandGo(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated code")
	}
	codegentest.NeedsBudgetControls(t)
	goBin := "go"
	off, err := pass.Settings{}.With(corepass.PassOperatorDispatch, 0)
	if err != nil {
		t.Fatal(err)
	}
	var grammars []readerGrammar
	var runs []readerRun
	var want []string
	for i, c := range append(codegentest.OperatorDispatchDemandCases(), codegentest.OperatorDispatchLiteralDemandCases()...) {
		grammars = append(grammars, readerGrammar{src: c.Src, stream: true})
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		prog, err := entry.Compile(g, entry.Options{Settings: off})
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range c.Inputs {
			for n := 0; n <= len(in); n++ {
				for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
					var total uint64
					// The error of the parse of the prefix alone does not matter: its units bound the sweep.
					_, _ = prog.ParseWith("main", in[:n], engine.ParseOptions{Unit: unit, ComputeReport: &total})
					for k := uint64(0); k <= total+1; k++ {
						for _, stream := range []bool{false, true} {
							v := readerRun{Grammar: i, Input: in[:n], Bytes: unit == input.Bytes, Chunks: chunks(in[:n], 1), Fail: true, Stream: stream, Compute: k}
							runs, want = append(runs, v), append(want, engineReaderRun(prog, v))
						}
					}
				}
			}
		}
	}
	for _, v := range operatorDispatchVariants {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			got := generatedReaderRuns(t, goBin, grammars, v.opts, runs)
			if len(got) != len(runs) {
				t.Fatalf("got %d results, want %d", len(got), len(runs))
			}
			for k, r := range runs {
				if !sameReaderResult(got[k], want[k], uint64(len(r.Input))) {
					t.Errorf("%v\n generated %s\n engine    %s", r, got[k], want[k])
				}
			}
		})
	}
}
