package engine

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// carryResults are the results of the carry cases (codegentest.CarryCases) whose result an activation
// that took a carry it must not take changes, by name.
var carryResults = map[string]string{
	"activations of two rules":                 `((lhs:(op:"-" rhs:(op:"-" rhs:(op:"-" rhs:(op:"-" rhs:(op:"-" rhs:"a"@e)@e)@e)@e)@e)@e op:"" rhs:""@f)@e)@main`,
	"activations of two rules after a postfix": `((lhs:(lhs:(op:"-" rhs:(op:"-" rhs:"a"@e)@e)@e op:"" rhs:(lhs:""@f op:"?")@f)@e op:"" rhs:""@f)@e)@main`,
	"backtrack before the carry, then a match": `((op:"-" rhs:(lhs:(lhs:"n"@e op:("!" "?"))@e op:("!" "?"))@e)@e)@main`,
}

// TestOperatorsCarryUnits pins the compute units of the carry cases (codegentest.CarryCases) on every
// backend in both position units: the carry of an Operators Rule saves the evaluations that a level
// would repeat where a nested level ended, and nothing more, and passes into and out of no
// activation (spec/runtime/parsing.md, Expressions That Repeat Cost). The reference build
// sxir_reference_no_carry takes no carry: it evaluates instead, checks that each evaluation settles
// the outcome that the carry holds, and gives its units back, so the units are the same there, and
// the units that it evaluated again (state.CarryShadowRepeated) are the repeated units of the case,
// which a parser without the carry counts on top (codegentest.NoCarryMismatches). The test is not
// parallel, so that the counter of the reference build counts only its parses.
func TestOperatorsCarryUnits(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build counts no compute units")
	}
	for _, c := range codegentest.CarryCases() {
		prog := mustCompile(t, c.Src)
		first := ""
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
				at := fmt.Sprintf("%s with %v in %v", codegentest.CarryCaseString(c), b, unit)
				var used sxirruntime.ComputeReport
				before := state.CarryShadowRepeated()
				n, err := prog.ParseWith("", c.Input, ParseOptions{Backend: b, Unit: unit, ComputeReport: &used})
				repeated := state.CarryShadowRepeated() - before
				got := ""
				if err != nil {
					got = "error: " + err.Error()
				} else {
					got = n.String()
				}
				if first == "" {
					first = got
				}
				if want, ok := carryResults[c.Name]; ok && got != want {
					t.Errorf("%s: %s, want %s", at, got, want)
				} else if got != first {
					t.Errorf("%s: %s, but %s on %v", at, codegentest.Clip(got, 200), codegentest.Clip(first, 200), Closure)
				}
				if used.Units != c.Units {
					t.Errorf("%s: %d units, want %d", at, used.Units, c.Units)
				}
				if state.CarryShadow && repeated != c.Repeated {
					t.Errorf("%s: the reference build evaluated %d units again in place of carries, want %d", at, repeated, c.Repeated)
				}
			}
		}
	}
}

// TestOperatorsCarryDocumentUnits pins that a Document parse counts the units of an ordinary parse in
// the carry cases with variables: an assignment that changes the environment refuses the carry in
// both, and an equal assignment, which keeps the environment in a Document parse too though the
// variable holds the stamp of its assignment there, takes it in both.
func TestOperatorsCarryDocumentUnits(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build counts no compute units")
	}
	cases := 0
	for _, c := range codegentest.CarryCases() {
		if !strings.HasPrefix(c.Src, "var ") {
			continue
		}
		cases++
		prog := mustCompile(t, c.Src)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
				at := fmt.Sprintf("%s with %v in %v", codegentest.CarryCaseString(c), b, unit)
				var used sxirruntime.ComputeReport
				doc, err := prog.NewDocumentWith("", c.Input, ParseOptions{Backend: b, Unit: unit, ComputeReport: &used})
				if err != nil {
					t.Fatalf("%s: %v", at, err)
				}
				n, err := doc.Parse()
				want, werr := prog.ParseWith("", c.Input, ParseOptions{Backend: b, Unit: unit})
				if fmt.Sprint(n, err) != fmt.Sprint(want, werr) {
					t.Errorf("%s: the Document parse gave %v, %v, an ordinary parse %v, %v", at, n, err, want, werr)
				}
				if used.Units != c.Units {
					t.Errorf("%s: the Document parse counted %d units, want the %d of an ordinary parse", at, used.Units, c.Units)
				}
			}
		}
	}
	if cases < 2 {
		t.Fatalf("%d carry cases with variables, want the two of the environment", cases)
	}
}
