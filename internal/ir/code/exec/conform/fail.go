package conform

import (
	"fmt"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

// Summaries is an Impl that provides the failure summaries of the cases (ref.Config.Summaries).
type Summaries interface {
	// Summary returns the implementation's summary of the index in ref.Config.Summaries.
	Summary(index int64) any
}

// SummaryOp is the operation that conformance cases use to name a failure summary of the case's
// configuration (Summaries.Summary). It is not an operation of the parser VM.
const SummaryOp = "test.summary"

// FailOps are the operations of the failure summaries (design record 095) and rule.rec, which the
// skip of a call reads of its rule. fail.examined reads the input at the position, which the model
// states for each summary (ref.SummarySpec.Examined); a target whose summaries examine its own input
// lists it only where the cases' summaries match that input.
var FailOps = []string{"fail.steps", "fail.kind", "fail.exp", "fail.rule", "fail.body", "fail.slots", "fail.fresh", "fail.examined", "rule.rec"}

// FailModule returns the declarations of RuleModule with SummaryOp.
func FailModule() *code.Module {
	m := RuleModule()
	m.AddOp(&code.Op{Name: SummaryOp, Component: exec.Rules, Params: []code.Param{code.P("index", code.TInt)},
		Results:  []code.Type{code.THandle(exec.Summary)},
		Contract: "Returns the failure summary of the index in the case's configuration."})
	addExpOp(m)
	return m
}

// FailConfig returns the configuration of the cases of the failure summaries: three rules, the first
// and the last on a cycle of calls, and the summaries that the walk of the first reaches.
func FailConfig() ref.Config {
	cfg := RuleConfig(ref.RuleSpec{Rec: true}, ref.RuleSpec{}, ref.RuleSpec{Rec: true, Captures: 1})
	exp, frame := func(id int64) ref.SummaryStep { return ref.SummaryStep{Kind: exec.FailExp, Exp: id} },
		func(slots int64, fresh bool) ref.SummaryStep {
			return ref.SummaryStep{Kind: exec.FailFrame, Slots: slots, Fresh: fresh}
		}
	call := func(rule, body int64) ref.SummaryStep {
		return ref.SummaryStep{Kind: exec.FailCall, Rule: rule, Body: body}
	}
	cfg.Summaries = []ref.SummarySpec{
		{Steps: []ref.SummaryStep{exp(3), frame(2, false), call(0, 1), frame(0, true), call(2, 2), exp(4)}, Examined: 1},
		{Steps: []ref.SummaryStep{exp(5), call(1, 2)}, Examined: 2},
		// A body that fails without an event of its own, as a failed predicate does.
		{Examined: 0},
	}
	return cfg
}

// FailCases returns the handwritten conformance cases of the failure summaries, in one module: a walk
// that reads every step of every summary the first reaches, as skipFail does, and the examined input
// and the nesting flag of each rule called on the way. As with Cases, the model checks each case first.
func FailCases() []Case {
	m := FailModule()
	var cs []Case
	add := func(name string, body func(b *code.Builder)) {
		cs = append(cs, Case{Module: m, Func: m.AddFunc(name, nil, nil, ruleFeatures, body), Config: FailConfig()})
	}
	summary := func(i int64) code.Expr { return code.C(SummaryOp, code.Int(i)) }
	rule := func(i int64) code.Expr { return code.C(RuleOp, code.Int(i)) }
	i := code.Int
	add("fail_walk", func(b *code.Builder) {
		b.SetReg(exec.Pos, i(3))
		// The expectations of the summaries, made first and out of order, so that each expectation that
		// fail.exp returns is told by its identity, not by the order in which the walk meets it.
		for _, id := range []int64{5, 3, 4, 6} {
			b.Let(fmt.Sprintf("e%d", id), code.C(ExpOp, i(id)))
		}
		b.Assert(code.Eq(code.C("fail.steps", summary(0)), i(6)), "the summary has its steps")
		b.Assert(code.Eq(code.C("fail.examined", summary(0)), i(4)), "the first terminals examine one unit")
		b.Var("k", code.TInt)
		walk := func(f code.Expr, label string) {
			b.For(label, code.Assign("k", i(0)), code.Lt(code.L("k"), code.C("fail.steps", f)), code.Assign("k", code.Add(code.L("k"), i(1))), func(b *code.Builder) {
				kind := b.Let(label+"Kind", code.C("fail.kind", f, code.L("k")))
				b.IfElse(code.Eq(kind, i(exec.FailExp)), func(b *code.Builder) {
					b.Let(label+"Exp", code.C("fail.exp", f, code.L("k")))
				}, func(b *code.Builder) {
					b.IfElse(code.Eq(kind, i(exec.FailFrame)), func(b *code.Builder) {
						b.Let(label+"Slots", code.C("fail.slots", f, code.L("k")))
						b.Let(label+"Fresh", code.C("fail.fresh", f, code.L("k")))
					}, func(b *code.Builder) {
						r := b.Let(label+"Rule", code.C("fail.rule", f, code.L("k")))
						b.Let(label+"Rec", code.C("rule.rec", r))
						body := b.Let(label+"Body", code.C("fail.body", f, code.L("k")))
						b.Let(label+"Steps", code.C("fail.steps", body))
						b.Let(label+"Examined", code.C("fail.examined", body))
					})
				})
			})
		}
		walk(summary(0), "outer")
		walk(summary(1), "inner")
		b.Assert(code.Eq(code.C("fail.steps", summary(2)), i(0)), "a summary may have no step")
		b.Assert(code.C("rule.rec", rule(0)), "a rule on a cycle of calls takes a nesting level")
		b.Assert(code.Not(code.C("rule.rec", rule(1))), "a rule on no cycle takes none")
	})
	return cs
}
