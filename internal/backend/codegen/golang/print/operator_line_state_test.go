package print_test

import (
	"maps"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	gobackend "syntaxir.dev/sxir/internal/backend/codegen/golang"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// lineStateOpts generate the parsers with the setting operator-line-state on, in each form of the levels
// of an Operators Rule that it acts in: those that share a carry and those that return their outcomes.
var lineStateOpts = []struct {
	name string
	opts common.GenOptions
}{
	{"carry", common.GenOptions{Opt: map[string]int{gobackend.OperatorLineState: 1}}},
	{"returned", common.GenOptions{Opt: map[string]int{gobackend.OperatorLineState: 1, gobackend.ReturnedOperators: 1}}},
}

// lineStateCases are returnedCases and the edges of lines that change each kind of state, in operators
// that match and are not applied (codegentest.OperatorLineStateCases).
func lineStateCases() []codegentest.Case {
	return append(returnedCases(), codegentest.OperatorLineStateCases()...)
}

// TestOperatorLineStateUnits compares the parsers whose Operators Rules keep only the state that their
// lines change, Node, recognizer and typed, with the engine on lineStateCases: results, expectations,
// errors and compute units, also with the values of the typed table in registers of their Go types.
func TestOperatorLineStateUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	for _, v := range lineStateOpts {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, "go", lineStateCases(), v.opts, nil) {
				t.Error(m)
			}
		})
		t.Run(v.name+", typed registers", func(t *testing.T) {
			t.Parallel()
			opts := common.GenOptions{Opt: map[string]int{typedlower.TypedLowering: 1}}
			maps.Copy(opts.Opt, v.opts.Opt)
			for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, "go", lineStateCases(), opts, nil) {
				t.Error(m)
			}
		})
		t.Run(v.name+", typed values", func(t *testing.T) {
			t.Parallel()
			codegentest.GeneratedTypesCorpus(t, "go", lineStateCases(), v.opts)
		})
	}
}

// TestOperatorLineStateInsertion compares the parsers whose Operators Rules keep only the state that
// their lines change with the engine in the missing-token mode: Node, typed and recognize-only.
func TestOperatorLineStateInsertion(t *testing.T) {
	t.Parallel()
	cases := staticInsertionCases(t)
	codegentest.EachMode(t, func(t *testing.T) {
		for _, v := range lineStateOpts {
			for _, m := range codegentest.GeneratedParsersInsertionMismatches(t, "go", cases, v.opts, 8, nil) {
				t.Error(v.name, m)
			}
			for _, m := range codegentest.GeneratedTypesInsertionMismatches(t, "go", cases, v.opts, 8) {
				t.Error(v.name, m)
			}
			for _, m := range codegentest.GeneratedRecognizersMismatches(t, "go", cases, v.opts, 8, nil) {
				t.Error(v.name, m)
			}
		}
	})
}

// TestOperatorLineStateAgree compares the parsers with the setting with those without it on what the
// comparisons with the engine leave out (operatorFormsAgree): the smallest limits, reader parses, traces,
// the missing-token mode and Documents.
func TestOperatorLineStateAgree(t *testing.T) {
	t.Parallel()
	for _, v := range lineStateOpts {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			differ := 0
			operatorFormsAgree(t, v.opts, common.GenOptions{}, func(name, first, second string) {
				if first != second {
					differ++
				}
			})
			if differ < 5 {
				t.Errorf("the setting changes the parsers of %d cases", differ)
			}
		})
	}
}

// TestOperatorLineStateGrammars compares the parsers of the grammars of operatorGrammarsAgree generated
// with both settings of the levels with the engine.
func TestOperatorLineStateGrammars(t *testing.T) {
	t.Parallel()
	operatorGrammarsAgree(t, lineStateOpts[1].opts, func(t *testing.T, _, code string) {
		if !strings.Contains(code, "p.Settled.Op, p.Settled.Start, p.Settled.End") {
			t.Error("no Operators Rule holds the match of an operator field by field")
		}
	})
}
