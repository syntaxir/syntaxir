package engine

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestElementWiseUnitsOracle checks the oracle that the conformance of element-wise list actions is
// measured against: a grammar G whose action applies map, filter or a chain of them to the capture
// of a repetition counts, in a parse from scratch, the units of the grammar G′ whose action returns
// that capture as it is, plus what the Compute Units table of spec/runtime/parsing.md gives for the
// functions. A map over N elements visits and builds one element for each, 2N; a filter that keeps K
// of them visits N and builds K; a chain counts the sum over its functions. The lambdas build no
// values and compare no strings, so they count nothing of their own. The map that projects a field
// covers a projected repetition (Evaluations of Rules), whose elements build no value of their own.
// Every backend in both position units counts the same.
func TestElementWiseUnitsOracle(t *testing.T) {
	t.Parallel()
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build counts no compute units")
	}
	const rules = "\nrule item = b:\"!\"? i:ident \";\"\nrule ident = [a-z]+\n"
	const keep = "(x) => x.$b != nil"
	grammar := func(action string) string { return "@start\nrule file = items:(item)* => " + action + rules }
	base := mustCompile(t, grammar("$items"))
	inputs := []string{"", "a;", "!a;", "a;!b;", "!a;!b;c;", strings.Repeat("ab;!c;", 20), strings.Repeat("!x;", 7)}
	for _, c := range []struct {
		action string
		extra  func(n, k uint64) uint64
	}{
		{"map($items, (x) => x)", func(n, k uint64) uint64 { return 2 * n }},
		{"map($items, (x) => x.$i)", func(n, k uint64) uint64 { return 2 * n }},
		{"filter($items, " + keep + ")", func(n, k uint64) uint64 { return n + k }},
		{"map(filter($items, " + keep + "), (x) => x)", func(n, k uint64) uint64 { return n + 3*k }},
		{"filter(map($items, (x) => x), " + keep + ")", func(n, k uint64) uint64 { return 3*n + k }},
		{"map(map($items, (x) => x), (x) => x)", func(n, k uint64) uint64 { return 4 * n }},
	} {
		t.Run(c.action, func(t *testing.T) {
			t.Parallel()
			p := mustCompile(t, grammar(c.action))
			for _, input := range inputs {
				n, k := uint64(strings.Count(input, ";")), uint64(strings.Count(input, "!"))
				for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
					for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
						at := fmt.Sprintf("%q on %s in %s", input, backend, unit)
						var got, want sxirruntime.ComputeReport
						if _, err := p.ParseWith("file", input, ParseOptions{Backend: backend, Unit: unit, ComputeReport: &got}); err != nil {
							t.Fatalf("%s: %v", at, err)
						}
						if _, err := base.ParseWith("file", input, ParseOptions{Backend: backend, Unit: unit, ComputeReport: &want}); err != nil {
							t.Fatalf("%s, returning the capture: %v", at, err)
						}
						if want.Units += c.extra(n, k); got.Units != want.Units {
							t.Errorf("%s: %d units, want %d: those of the capture returned as it is plus the functions' for N=%d, K=%d", at, got.Units, want.Units, n, k)
						}
					}
				}
			}
		})
	}
}
