package corepass

import (
	"testing"

	"syntaxir.dev/sxir/internal/ir/core"
)

// TestStreamOnInsertionCycleError requires a #stream on a left-recursion cycle that exists only with
// token insertion to be rejected too: a grammar must be valid whether or not insertion is enabled.
// a = b? #stream and b = #missing a: the #missing node is nullable only with insertion, so a and b
// are on a cycle of that parse alone.
func TestStreamOnInsertionCycleError(t *testing.T) {
	t.Parallel()
	stream := &core.Stream{Repeat: &core.Repeat{Max: -1, Body: lit("x")}}
	m := module(
		rule(0, "a", seq(&core.Opt{Body: &core.Call{Rule: 1}}, stream)),
		rule(1, "b", seq(&core.Missing{Lit: lit("v"), Body: lit("v")}, &core.Call{Rule: 0})),
	)
	core.Analyze(m)
	f := Compute(m, nil)
	if f.Rules[0].Cycle != 0 {
		t.Fatalf("Cycle = %d without insertion, want 0: the cycle needs the #missing node", f.Rules[0].Cycle)
	}
	if f.Rules[0].CycleIns == 0 {
		t.Fatalf("CycleIns = 0 with insertion, want the cycle of a")
	}
	errs := f.Errors(m, true)
	if len(errs) != 1 || errs[0].Node != stream || errs[0].Rule != m.Rules[0] || errs[0].Msg != "#stream cannot be used in rule a, which is on a left-recursion cycle; growing the recursion would re-evaluate elements already delivered" {
		t.Fatalf("insertion cycle: %+v", errs)
	}
}
