package corepass

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/ir/core"
)

// TestStrictAnalysis checks the analysis of the strict pass of a parse with recovery enabled, in
// which a #recover is inert and its skip makes no call, on a grammar whose only left-recursion
// cycle closes through a skip: s calls t, t calls s2 first, and the skip of s2 calls s. Without
// recovery the grammar has no cycle (Cycle* strict facts), while the recovery analysis has the cycle
// of the three rules. On that cycle t can fail, by reading the failing seed of the growing leader,
// so the recovery of s can recover: whether a #recover can recover is decided by the analyses of
// the recovery passes (recoverCanFail), not by the strict one, which proves t to succeed.
func TestStrictAnalysis(t *testing.T) {
	const ruleS, ruleT, ruleS2 = 0, 1, 2
	outer := &core.Recover{Body: &core.Call{Rule: ruleT}, Skip: lit("!")}
	m := module(
		rule(ruleS, "s", outer),
		rule(ruleT, "t", choice(seq(&core.Call{Rule: ruleS2}, lit("k")), lit(""))),
		rule(ruleS2, "s2", &core.Recover{Body: lit("x"), Skip: &core.Call{Rule: ruleS}}),
	)
	f := Compute(m, nil)
	for _, id := range []int{ruleS, ruleT, ruleS2} {
		r := f.Rules[id]
		if r.Cycle == 0 {
			t.Errorf("rule %d: no cycle in the recovery analysis, want the cycle through the skip", id)
		}
		if r.CycleStrict != 0 || r.LeaderStrict || r.MemberStrict || len(r.LeftCallsStrict) > 1 {
			t.Errorf("rule %d: strict facts %+v, want no cycle", id, r)
		}
		if !r.Recovers || !r.RecoversIns {
			t.Errorf("rule %d: Recovers = false", id)
		}
	}
	if slices.Contains(f.Rules[ruleS2].LeftCallsStrict, ruleS) || !slices.Contains(f.Rules[ruleS2].LeftCalls, ruleS) {
		t.Errorf("left calls of s2: strict %v, recovery %v; want the skip's call of s in the recovery analysis only", f.Rules[ruleS2].LeftCallsStrict, f.Rules[ruleS2].LeftCalls)
	}
	if !f.Rules[ruleT].SucceedsStrict || f.Rules[ruleT].Succeeds {
		t.Errorf("t: SucceedsStrict %t, Succeeds %t; want proven only in the strict analysis", f.Rules[ruleT].SucceedsStrict, f.Rules[ruleT].Succeeds)
	}
	if !f.c.recoverCanFail(outer, plainAnalysis) || !f.c.recoverCanFail(outer, insertionAnalysis) {
		t.Error("the recovery of s cannot recover, want it can: its expression can fail on the cycle of the recovery analysis")
	}
	// The mutant that decides by the strict analysis proves the expression to succeed, which the
	// check above rejects.
	if !f.c.alwaysSucceeds(outer.Body, strictAnalysis) {
		t.Error("the strict analysis does not prove the expression of s to succeed: the test no longer separates the analyses")
	}
}
