package flowplan_test

import (
	"context"
	"errors"
	"testing"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/flowlower"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
)

// The table of the insertion program keeps the leaders of a parse with insertion when the sure
// recoveries are computed: u is on a left-recursion cycle only where the literal before its call is
// inserted, so the analysis of a parse without insertion makes it no leader, and a plan that read that
// would run it flat, though the runtime grows it.
func TestSureRecoveriesKeepsTheLeadersOfTheTable(t *testing.T) {
	ir, rules := tableIR(t, "rule main = u #recover(skip=\"!\") $$\nrule u = \"(\" #missing u \"k\" / \"\"", check.BuildValues)
	m := ir.M
	var u *core.Rule
	for _, r := range rules {
		if r.Name == "u" && !r.Novalue {
			u = m.Rules[r.ID]
		}
	}
	if u == nil || u.Policy.Leader {
		t.Fatalf("u is no rule or a leader without insertion: %v", u)
	}
	// The policies of the insertion program (check.Model.InsertionFlags).
	u.Policy.Leader = true
	core.Analyze(m)
	want := make([]core.Policy, len(m.Rules))
	for i, r := range m.Rules {
		want[i] = r.Policy
	}
	if sure := flowplan.SureRecoveries(m, true, nil); len(sure) != 0 {
		t.Errorf("%d recoveries are sure with insertion, want none", len(sure))
	}
	for i, r := range m.Rules {
		if r.Policy.Leader != want[i].Leader || r.Policy.Rec != want[i].Rec {
			t.Errorf("rule %s: leader %v and recursive %v, want %v and %v", r.Name, r.Policy.Leader, r.Policy.Rec, want[i].Leader, want[i].Rec)
		}
	}
	if err := core.CheckAttributes(m); err != nil {
		t.Errorf("the node attributes do not follow the policies: %v", err)
	}
	if flowlower.LocalRule(u) {
		t.Error("the leader u may run flat")
	}

	// A search that its control cancels unwinds, and the module keeps its leaders.
	ctx, stop := context.WithCancel(context.Background())
	stop()
	err := func() (err error) {
		defer cancel.Recover(&err)
		flowplan.SureRecoveries(m, true, &cancel.Control{Ctx: ctx, Steps: cancel.PollStride - 1})
		return nil
	}()
	if !errors.Is(err, context.Canceled) || !u.Policy.Leader {
		t.Errorf("a cancelled search: %v, u a leader %v; want the cancellation and a leader", err, u.Policy.Leader)
	}
}
