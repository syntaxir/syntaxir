package opttest

import (
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// TestTwinCallsCountTheirUnits pins the units of the grammars whose memoized rule n is called at one
// position for its value twice and then where its value is not used: in a rule body with an action,
// in an operand line with an action and in the element of a projected repetition. The specification
// makes the third call evaluate the value-free twin of n (Evaluations of Rules in
// spec/runtime/parsing.md), whose memo entries are its own, so the call is no memo hit: the parses
// count 19, 19 and 23 units on every engine. A body or a line that built its value would call n and
// count 15 (records 154 and 155), and a program that built the element of the projected repetition,
// as the internal option NoProjections does, would count 19 for the third grammar: these counts are
// the normative ones. The generated parsers are held to the engine's units on the same grammars by
// TestOptimizationDisabledUnits and TestOptimizationDisabledTSParity.
func TestTwinCallsCountTheirUnits(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, src string
		units     uint64
	}{
		{"bodies", codegentest.TwinBodies, 19},
		{"lines", codegentest.TwinLines, 19},
		{"projections", codegentest.TwinProjections, 23},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, err := compiletest.Parse(c.src)
			if err != nil {
				t.Fatal(err)
			}
			prog, err := entry.Compile(g, entry.Options{})
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
				var units sxirruntime.ComputeReport
				if _, err := prog.ParseWith("", "12 ", engine.ParseOptions{Backend: b, ComputeReport: &units}); err != nil {
					t.Fatalf("%v: %v", b, err)
				}
				if units.Units != c.units {
					t.Errorf("%v: %d units, want %d", b, units.Units, c.units)
				}
			}
		})
	}
	// Without projections the element of the repetition builds its value, so its call of n is a memo
	// hit: the case tells the two forms apart.
	g, err := compiletest.Parse(codegentest.TwinProjections)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := entry.Compile(g, entry.Options{Compile: check.Options{NoProjections: true}})
	if err != nil {
		t.Fatal(err)
	}
	var units sxirruntime.ComputeReport
	if _, err := plain.ParseWith("", "12 ", engine.ParseOptions{ComputeReport: &units}); err != nil {
		t.Fatal(err)
	}
	if units.Units != 19 {
		t.Errorf("without projections: %d units, want 19", units.Units)
	}
}
