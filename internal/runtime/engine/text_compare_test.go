package engine

import (
	"testing"

	"syntaxir.dev/sxir/internal/bench/textcompare"
	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestTextFieldComparisons checks that the backends agree on comparisons of string fields, with
// and without budget controls.
func TestTextFieldComparisons(t *testing.T) {
	t.Parallel()
	prog := compileBare(t, textcompare.Grammar, checkpkg.Options{})
	limits := runtime.Limits{Compute: 1 << 40}
	for _, controlled := range []bool{false, true} {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			for _, input := range textcompare.Inputs {
				opts := ParseOptions{Backend: Closure, Unit: unit}
				if controlled {
					opts.Limits = limits
				}
				want := codegentest.ResultJSON(prog.ParseWith("main", input, opts))
				for _, backend := range []Backend{Bytecode, BytecodeIterative} {
					opts.Backend = backend
					if got := codegentest.ResultJSON(prog.ParseWith("main", input, opts)); got != want {
						t.Errorf("controlled=%t %s/%s %q:\n got %s\nwant %s", controlled, backend, unit, input, got, want)
					}
				}
			}
		}
	}
}

// parseSteps parses input as ParseWith does, under budget controls, and returns the steps used and
// the result.
func parseSteps(t *testing.T, prog *Program, backend Backend, unit sxirinput.PositionUnit, input string) (uint64, string) {
	t.Helper()
	o := ParseOptions{Backend: backend, Unit: unit, Limits: runtime.Limits{Compute: 1 << 40}}
	active, _, control, err := prog.admitParse("main", o, optionsFamily(o), false, textSource(input))
	if err != nil {
		t.Fatal(err)
	}
	p := state.AcquirePooledParser(&active.sharedProgram)
	defer p.ReleaseBatchScratch()
	p.Input = state.NewControlledTextInput(input, o.Unit, true, p.Scratch, control)
	p.MaxDepth, _ = state.DepthLimit(o, o.Backend) // the options of these tests are valid
	p.DeferMemo = true
	n, err := active.Run(p, o.Backend, "main")
	return control.Used, codegentest.ResultJSON(value.NodeOf(n, p.Input.Positions()), err)
}

// textCompareEdgeGrammar compares fields in actions that fail, read the built-in members of a
// node, or nest comparisons and other operations in the operands of a comparison. The comparisons
// the checker rejects are in textCompareRejected.
const textCompareEdgeGrammar = `type Name = { Text string }
type Ops = { Eq bool; Ne bool; Lt bool; Le bool; Gt bool; Ge bool }
rule main = absent / builtin / listed / mixed / nested
rule absent = "?" a:name? "!" => Ops{Eq: $a.(Name).Text == "x"}
rule builtin = "^" a:word => Ops{Eq: $a.Start == 1, Ne: $a.End != 2, Lt: $a.Start < $a.End}
rule listed = "~" a:word => Ops{Lt: text($a) < "m"}
rule mixed = "=" a:name => Ops{Ge: $a.Text >= "b"}
rule nested = "&" a:name "," b:name => Ops{Eq: ($a.Text == "x") == ($b.Text != "y"), Ne: $a.Text != "" && $b.Text != "", Lt: $a.Text < $b.Text + "z", Le: $a.Text <= $b.Text || $a.Text == "", Gt: $a.Text > $b.Text, Ge: $b.Text == $a.Text}
rule word = [a-z]+
rule name Name = t:([a-z]+) #atomic => Name{Text: text($t)}`

// TestTextFieldComparisonEdges checks that the backends agree on the comparisons of
// textCompareEdgeGrammar, including the errors, with and without budget controls.
func TestTextFieldComparisonEdges(t *testing.T) {
	t.Parallel()
	inputs := []string{"?!", "?a!", "#a", "^ab", "^m", "~ab", "=a", "&x,y", "&a,b", "&b,a", "&ab,ab"}
	prog := compileBare(t, textCompareEdgeGrammar, checkpkg.Options{})
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		for _, input := range inputs {
			// The reference build has no budget controls to compare against.
			var wantResult string
			if state.BudgetControlsEnabled {
				_, wantResult = parseSteps(t, prog, Closure, unit, input)
			}
			wantUncontrolled := codegentest.ResultJSON(prog.ParseWith("main", input, ParseOptions{Backend: Closure, Unit: unit}))
			for _, backend := range []Backend{Bytecode, BytecodeIterative} {
				if state.BudgetControlsEnabled {
					if _, gotResult := parseSteps(t, prog, backend, unit, input); gotResult != wantResult {
						t.Errorf("%s/%s %q: %s\nwant %s", backend, unit, input, gotResult, wantResult)
					}
				}
				if got := codegentest.ResultJSON(prog.ParseWith("main", input, ParseOptions{Backend: backend, Unit: unit})); got != wantUncontrolled {
					t.Errorf("%s/%s %q uncontrolled:\n got %s\nwant %s", backend, unit, input, got, wantUncontrolled)
				}
			}
		}
	}
}
