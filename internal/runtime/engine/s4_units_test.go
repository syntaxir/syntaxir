//go:build sxir_s4 && !sxir_budget_controls_reference

package engine

import (
	"errors"
	"fmt"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// s4UnitGrammars are grammars whose parses charge units on the paths of the S4 engine that count
// them in a local counter and charge the counter in batches: frames of every kind, terminals and
// scans in the inner loop, and calls that leave it for the generic protocol.
var s4UnitGrammars = []s4Case{
	{"", "rule main = value $$\nrule value = obj / arr / num\nrule obj = \"{\" (pair (\",\" pair)*)? \"}\"\nrule pair = k:num \":\" v:value\nrule arr = \"[\" (value (\",\" value)*)? \"]\"\nrule num = [0-9]+",
		[]string{"1", "[1,2,[3]]", "{1:[2,{3:4}],5:6}", "[1,2,", "{1:}"}, sxirruntime.Limits{}, 0},
	{"", "rule main = e $$\nrule e = \"(\" e \")\" / \"x\"", []string{"((((x))))", "((x)"}, sxirruntime.Limits{}, 0},
	{"", "rule main = &item &item \"ab!\" / item \"?\"\nrule item = a \"b\"\nrule a = \"a\"", []string{"ab!", "ab?", "ab"}, sxirruntime.Limits{}, 0},
	{"", "rule main = (p / q) $$\nrule p = \"a\" \";\" #missing \"b\"\nrule q = \"a\" \";\" #missing \"c\"", []string{"ac", "ab", "a;c"}, sxirruntime.Limits{}, 1},
}

// s4LimitOutcome parses in with prog on the backend b within the compute limit and returns the
// outcome: the value or the error, with the fields of a LimitError that do not name a place.
func s4LimitOutcome(prog *Program, b Backend, c s4Case, in string, compute uint64) string {
	var units uint64
	l := c.limits
	l.Compute = compute
	o := ParseOptions{Backend: b, Expectations: true, Limits: l, ComputeReport: &units, MissingTokens: c.missing}
	v, err := prog.ParseWith("", in, o)
	var le *sxirruntime.LimitError
	if errors.As(err, &le) {
		return fmt.Sprintf("limit %v: limit %d used %d requested %d | %d units", le.Kind, le.Limit, le.Used, le.Requested, units)
	}
	return fmt.Sprintf("%v | %v | %d units", v, err, units)
}

// TestS4ComputeLimitSweep checks that the S4 engine charges units where the closure backend does:
// with every compute limit up to the units of the whole parse, both stop at the same unit with the
// same counts, or both finish with the same result. Units that a run of events counts in a local
// counter reach the budget in a batch at the event that the budget checks (state.BudgetControl.TripIn),
// so a batch that crossed a check, or a counter that was not charged before a primitive that checks
// the budget, makes the engine stop at another unit, or not at all, at some limit of the sweep.
func TestS4ComputeLimitSweep(t *testing.T) {
	const maxSweep = 2000
	for _, c := range append(s4UnitGrammars, s4MutantCases...) {
		prog := mustCompile(t, c.grammar)
		for _, in := range c.inputs {
			var total uint64
			o := ParseOptions{Backend: Closure, Expectations: true, Limits: c.limits, ComputeReport: &total, MissingTokens: c.missing}
			_, _ = prog.ParseWith("", in, o)
			if total == 0 || total > maxSweep {
				t.Fatalf("%q on %q: %d units, want 1 to %d for the sweep", c.grammar, in, total, maxSweep)
			}
			for l := uint64(1); l <= total+1; l++ {
				ref := s4LimitOutcome(prog, Closure, c, in, l)
				if got := s4LimitOutcome(prog, Bytecode, c, in, l); got != ref {
					t.Errorf("%q on %q, compute limit %d:\n S4      %s\n closure %s", c.grammar, in, l, got, ref)
					break
				}
			}
		}
	}
}
