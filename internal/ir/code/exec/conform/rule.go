package conform

import (
	"fmt"
	"math/rand/v2"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

// Observer is an Impl that provides a component whose state the model exposes for comparison
// (ref.Model.Observe). After each call of an operation that writes the component, the harness compares
// what the implementation reports with the model's.
type Observer interface {
	// Observe returns the state of the component as the model's Observe lists it, for a component
	// that the implementation provides, and nil for any other.
	Observe(component string) []string
}

// Bodies is an Impl that provides the invocations of rule bodies that generated calls pass (exec.Body).
type Bodies interface {
	// Body returns the implementation's invocation of the body of the rule with the index in
	// ref.Config.RuleVars.
	Body(index int64) any
}

// BodyOp is the operation that conformance cases use to make the invocation of a rule's body
// (Bodies.Body). It is not an operation of the parser VM.
const BodyOp = "test.body"

// RuleOps are the operations of the rules that a parse from scratch and a Document parse read, with
// seen.defers, which tells the two kinds of parse apart for the deferral of memoization as rule.seen
// tells the rules apart.
var RuleOps = []string{
	"rule.memo", "rule.leader", "rule.plain", "rule.docMemo", "rule.docOnlyMemo",
	"rule.positional", "rule.id", "rule.seen", "rule.invoke", "rule.invokePlain", "seen.defers",
}

// ThrOps are the operations of the threshold policy (spec/runtime/parsing.md, Threshold Entries): the
// descriptors of a rule that tell whether the parse keeps threshold entries of it, whether it is a
// value-less lexical twin and whether it is a threshold rule, the evaluation in progress, the test of a
// distance and the start table.
var ThrOps = []string{"rule.threshold", "rule.lexical", "rule.reaches", "thr.enter", "thr.reach", "thr.long", "thr.far", "thr.marked", "thr.mark"}

// RuleRunOp is the operation that runs the invocation of a rule's body that a generated call passes
// (BodyOp), which only a target whose generated calls pass invocations provides.
const RuleRunOp = "rule.run"

// RuleRules is the number of rules that the cases of the rules name (ref.Config.RuleVars).
const RuleRules = 4

// RuleModule returns the declarations of DocModule, which hold the operations of the rules, with
// BodyOp.
func RuleModule() *code.Module {
	m := DocModule()
	m.AddOp(&code.Op{Name: BodyOp, Component: exec.Rules, Params: []code.Param{code.P("index", code.TInt)},
		Results:  []code.Type{code.THandle(exec.Body)},
		Contract: "Returns the invocation of the body of a rule of the case's configuration."})
	return m
}

// RuleConfig returns the configuration of a parse of the cases of the rules: the rules of specs, one
// variable that none reads, and a nesting limit of 8.
func RuleConfig(specs ...ref.RuleSpec) ref.Config {
	return ref.Config{Vars: []int64{0}, RuleVars: make([][]int64, len(specs)), RuleSpecs: specs, MaxDepth: 8}
}

var ruleFeatures = []string{"budget", "stream", "document", "observe", "missing"}

// RuleCases returns the handwritten conformance cases of the rules, in one module. As with Cases, the
// model checks each case first.
func RuleCases() []Case {
	m := RuleModule()
	var cs []Case
	add := func(name string, cfg ref.Config, body func(b *code.Builder)) {
		cs = append(cs, Case{Module: m, Func: m.AddFunc(name, nil, nil, ruleFeatures, body), Config: cfg})
	}
	rule := func(i int64) code.Expr { return code.C(RuleOp, code.Int(i)) }
	i, pos := code.Int, code.R(exec.Pos)
	ok := func(len int64) ref.Eval { return ref.Eval{OK: true, Len: len} }

	flags := []ref.RuleSpec{
		{Memo: true, DocMemo: true, Positional: true, Captures: 2},
		{DocMemo: true},
		{Leader: true, DocMemo: true, Rec: true, Captures: 1},
		{},
	}
	for _, doc := range []bool{false, true} {
		cfg := RuleConfig(flags...)
		cfg.Document = doc
		add(fmt.Sprint("rule_flags_document_", doc), cfg, func(b *code.Builder) {
			for k := range int64(RuleRules) {
				for _, o := range RuleOps[:slices.Index(RuleOps, "rule.invoke")] {
					b.Let(fmt.Sprintf("%s_%d", o[5:], k), code.C(o, rule(k)))
				}
			}
			b.Assert(code.Eq(code.C("rule.id", rule(2)), i(2)), "a rule's index is its identifier")
			b.Let("defers", code.C("seen.defers"))
		})
	}

	// The seen indexes number the rules that a parse from scratch memoizes and that lead no cycle, in
	// order; a stream parse and a Document parse memoize on the first call.
	seen := RuleConfig(ref.RuleSpec{Memo: true, Leader: true}, ref.RuleSpec{DocMemo: true}, ref.RuleSpec{Memo: true}, ref.RuleSpec{Memo: true})
	add("rule_seen", seen, func(b *code.Builder) {
		b.Assert(code.Eq(code.C("rule.seen", rule(0)), i(-1)), "a leader has no seen index")
		b.Assert(code.Eq(code.C("rule.seen", rule(1)), i(-1)), "a rule that only a Document memoizes has none")
		b.Assert(code.Eq(code.C("rule.seen", rule(2)), i(0)), "the first deferred rule has index 0")
		b.Assert(code.Eq(code.C("rule.seen", rule(3)), i(1)), "the next has index 1")
		b.Assert(code.C("seen.defers"), "a parse of a whole input defers")
	})
	for _, kind := range []string{"document", "stream"} {
		cfg := seen
		cfg.Document, cfg.Stream = kind == "document", kind == "stream"
		add("seen_defers_"+kind, cfg, func(b *code.Builder) {
			b.Assert(code.Not(code.C("seen.defers")), "the parse memoizes on the first call")
			b.Assert(code.Eq(code.C("rule.seen", rule(3)), i(1)), "the seen index is the grammar's")
		})
	}

	// In the missing-token mode, no rule that can insert a token is memoized, in a parse from scratch or
	// in a Document parse.
	for _, doc := range []bool{false, true} {
		cfg := RuleConfig(flags...)
		cfg.Document, cfg.Missing, cfg.MissingRules = doc, true, []bool{true, true, false, false}
		add(fmt.Sprint("rule_flags_missing_document_", doc), cfg, func(b *code.Builder) {
			b.Assert(code.C("missing.active"), "the parse is in the missing-token mode")
			for k := range int64(RuleRules) {
				for _, o := range []string{"rule.memo", "rule.docOnlyMemo"} {
					b.Let(fmt.Sprintf("%s_%d", o[5:], k), code.C(o, rule(k)))
				}
			}
		})
	}

	// A Document parse in the missing-token mode memoizes no rule that can insert a token but a leader,
	// whose growth keeps its seed in the memo.
	docMissing := RuleConfig(flags...)
	docMissing.Document, docMissing.Missing, docMissing.MissingRules = true, true, []bool{true, true, true, false}
	add("rule_flags_document_missing", docMissing, func(b *code.Builder) {
		b.Assert(code.C("missing.active"), "the parse is in the missing-token mode")
		b.Assert(code.Not(code.C("rule.docMemo", rule(0))), "a memoized rule that can insert is not")
		b.Assert(code.Not(code.C("rule.docMemo", rule(1))), "a rule that only a Document memoizes and that can insert is not")
		b.Assert(code.C("rule.docMemo", rule(2)), "a leader that can insert is")
		b.Assert(code.Not(code.C("rule.docMemo", rule(3))), "a rule that no parse memoizes is not")
	})

	add("rule_invoke", RuleConfig(ref.RuleSpec{Captures: 1, Body: []ref.Eval{ok(3), ok(0), {Len: 2}}}), func(b *code.Builder) {
		b.LetN([]string{"v1", "ok1"}, code.C("rule.invoke", rule(0), i(0)))
		b.Assert(code.And(code.L("ok1"), code.Eq(pos, i(3))), "a match moves the position to its end")
		b.LetN([]string{"v2", "ok2"}, code.C("rule.invoke", rule(0), i(2)))
		b.Assert(code.And(code.L("ok2"), code.Eq(pos, i(3))), "an empty match leaves the position")
		b.LetN([]string{"v3", "ok3"}, code.C("rule.invoke", rule(0), i(1)))
		b.Assert(code.Not(code.L("ok3")), "the body's third evaluation fails")
		b.SetReg(exec.Pos, i(7))
		b.LetN([]string{"v4", "ok4"}, code.C("rule.invoke", rule(0), i(0)))
		b.Assert(code.Not(code.L("ok4")), "every later evaluation does as the last one of the script")
	})

	// The captures that a match sets become fields of its value: rule.invoke charges the search for them
	// and the walk of the fields before each one, and nothing for a failure or a match that set none.
	add("rule_invoke_captures", RuleConfig(ref.RuleSpec{Captures: 3, Body: []ref.Eval{
		{OK: true, Len: 1, Captures: []int64{0, 2}}, {OK: true, Captures: []int64{2, 1, 0}}, {OK: true, Len: 2},
		{Captures: []int64{1}},
	}}), func(b *code.Builder) {
		for k := range 3 {
			b.LetN([]string{fmt.Sprint("v", k), fmt.Sprint("ok", k)}, code.C("rule.invoke", rule(0), i(0)))
		}
		b.Assert(code.Eq(pos, i(3)), "the captures leave the position to the body")
		b.LetN([]string{"v3", "ok3"}, code.C("rule.invoke", rule(0), i(0)))
		b.Assert(code.Not(code.L("ok3")), "a failure attaches no capture")
	})

	add("rule_invoke_errors", RuleConfig(ref.RuleSpec{Body: []ref.Eval{{OK: true, Len: 2, Errs: []int64{4, 5}}, {Errs: []int64{6}}}}),
		func(b *code.Builder) {
			b.LetN([]string{"v1", "ok1"}, code.C("rule.invoke", rule(0), i(0)))
			b.Assert(code.Eq(code.C("rec.mark"), i(2)), "the errors that the body recovered stay")
			b.LetN([]string{"v2", "ok2"}, code.C("rule.invoke", rule(0), i(0)))
			b.Assert(code.Eq(code.C("rec.mark"), i(3)), "a failed invocation leaves the errors to its caller")
		})

	add("rule_invoke_plain", RuleConfig(ref.RuleSpec{Body: []ref.Eval{
		{OK: true, Len: 4, Errs: []int64{1}}, {Len: 3, Errs: []int64{2, 3}},
	}}), func(b *code.Builder) {
		b.SetReg(exec.Pos, i(1))
		b.LetN([]string{"v1", "ok1"}, code.C("rule.invokePlain", rule(0), i(1)))
		b.Assert(code.And(code.L("ok1"), code.Eq(pos, i(5))), "a plain match moves the position to its end")
		b.LetN([]string{"v2", "ok2"}, code.C("rule.invokePlain", rule(0), i(0)))
		b.Assert(code.And(code.Not(code.L("ok2")), code.Eq(pos, i(5))), "a plain failure is at its start")
		b.Assert(code.Eq(code.C("rec.mark"), i(1)), "a plain failure drops the errors it recovered")
	})

	// A failed plain body leaves no token it inserted; a failed body of rule.invoke leaves them to its
	// caller.
	missingCfg := RuleConfig(ref.RuleSpec{Body: []ref.Eval{
		{Missing: []ref.MissingInsert{{Site: 1, Pos: 2, Err: 7}, {Site: 2, Pos: 2, Err: 8}, {Site: 1, Pos: 2, Err: 9}}},
		{OK: true, Len: 1, Missing: []ref.MissingInsert{{Site: 1, Pos: 2, Err: 10}}},
		{Missing: []ref.MissingInsert{{Site: 1, Pos: 2, Err: 11}, {Site: 3, Pos: 4, Err: 12}}},
	}}, ref.RuleSpec{Captures: 1, Body: []ref.Eval{{Missing: []ref.MissingInsert{{Site: 5, Pos: 0, Err: 13}}}}})
	missingCfg.Missing, missingCfg.MissingRules = true, []bool{true, true}
	add("rule_invoke_plain_missing", missingCfg, func(b *code.Builder) {
		b.LetN([]string{"v1", "ok1"}, code.C("rule.invokePlain", rule(0), i(0)))
		b.Assert(code.And(code.Eq(code.C("missing.mark"), i(0)), code.Eq(code.C("rec.mark"), i(0))),
			"a failed plain body leaves neither its tokens nor their errors")
		b.LetN([]string{"v2", "ok2"}, code.C("rule.invokePlain", rule(0), i(0)))
		b.Assert(code.And(code.L("ok2"), code.Eq(code.C("missing.mark"), i(1))), "a plain match keeps its token")
		b.LetN([]string{"v3", "ok3"}, code.C("rule.invokePlain", rule(0), i(0)))
		b.Assert(code.Eq(code.C("missing.mark"), i(1)), "a failure removes only the tokens it inserted")
		b.LetN([]string{"v4", "ok4"}, code.C("rule.invoke", rule(1), i(0)))
		b.Assert(code.Eq(code.C("missing.mark"), i(2)), "a failed body of rule.invoke leaves its token")
	})

	nesting := RuleConfig(ref.RuleSpec{Rec: true, Body: []ref.Eval{ok(1)}}, ref.RuleSpec{Body: []ref.Eval{ok(1)}})
	nesting.MaxDepth = 1
	add("rule_invoke_nesting", nesting, func(b *code.Builder) {
		b.Do("depth.enter")
		b.LetN([]string{"v1", "ok1"}, code.C("rule.invoke", rule(1), i(0)))
		b.Assert(code.Eq(code.C("depth.current"), i(1)), "a rule on no cycle takes no nesting level")
		b.Do("depth.exit")
		b.LetN([]string{"v2", "ok2"}, code.C("rule.invoke", rule(0), i(0)))
		b.Assert(code.Eq(code.C("depth.current"), i(0)), "a rule on a cycle gives its nesting level back")
		b.Do("depth.enter")
		b.LetN([]string{"v3", "ok3"}, code.C("rule.invoke", rule(0), i(0)))
		b.Assert(code.BoolC(false), "the nesting limit ends the parse")
	})

	limited := RuleConfig(ref.RuleSpec{Body: []ref.Eval{{OK: true, Len: 1, Charge: 3}}})
	limited.Limit = 10
	add("rule_invoke_budget", limited, func(b *code.Builder) {
		for k := range 4 {
			b.LetN([]string{fmt.Sprint("v", k), fmt.Sprint("ok", k)}, code.C("rule.invoke", rule(0), i(0)))
		}
		// In a metered implementation, the body's charges exceed the limit by the fourth call.
	})

	// The budget and the nesting limit both stop the call: it stops on the budget, whose unit the call
	// is charged before it takes the nesting level.
	both := RuleConfig(ref.RuleSpec{Rec: true, Body: []ref.Eval{ok(1)}})
	both.MaxDepth, both.Limit = 1, 5
	add("rule_invoke_budget_and_nesting", both, func(b *code.Builder) {
		b.Do("budget.charge", code.U64(5))
		b.Do("depth.enter")
		b.LetN([]string{"v1", "ok1"}, code.C("rule.invoke", rule(0), i(0)))
		b.Assert(code.BoolC(false), "the limits end the parse")
	})
	add("rule_invoke_plain_budget_and_nesting", both, func(b *code.Builder) {
		b.Do("budget.charge", code.U64(5))
		b.Do("depth.enter")
		b.LetN([]string{"v1", "ok1"}, code.C("rule.invokePlain", rule(0), i(0)))
		b.Assert(code.BoolC(false), "the limits end the parse")
	})

	// The invocation that a generated call passes runs the body at binding level 0, in a frame of its
	// own: it does not count in the statistics of a Document parse, whose caller counts it, and it
	// leaves the errors of a failure to its caller.
	runCfg := RuleConfig(ref.RuleSpec{Rec: true, Captures: 2, Body: []ref.Eval{
		{OK: true, Len: 2, Charge: 1, Touch: 4, Captures: []int64{1}}, {Len: 1, Errs: []int64{3}}, ok(0),
	}})
	runCfg.Document = true
	add("rule_run", runCfg, func(b *code.Builder) {
		b.SetReg(exec.Pos, i(1))
		b.LetN([]string{"h", "l"}, code.C("doc.enter", pos))
		b.LetN([]string{"v1", "ok1"}, code.C(RuleRunOp, code.C(BodyOp, i(0))))
		b.Assert(code.And(code.L("ok1"), code.Eq(pos, i(3))), "a match moves the position to its end")
		b.Assert(code.Eq(code.C("depth.current"), i(0)), "a rule on a cycle gives its nesting level back")
		b.Assert(code.Eq(code.C("doc.examined"), i(5)), "the body extends the examined input")
		b.LetN([]string{"v2", "ok2"}, code.C("rule.run", code.C(BodyOp, i(0))))
		b.Assert(code.Not(code.L("ok2")), "the body's second evaluation fails")
		b.Assert(code.Eq(code.C("rec.mark"), i(1)), "a failure leaves the errors it recovered to the caller")
		b.SetReg(exec.Pos, i(3))
		b.LetN([]string{"v3", "ok3"}, code.C(RuleRunOp, code.C(BodyOp, i(0))))
		b.Assert(code.And(code.L("ok3"), code.Eq(pos, i(3))), "an empty match leaves the position")
		b.Assert(code.Eq(code.C(DocStatOp, i(1)), i(0)), "the invocation does not count in the Document")
		b.Do("doc.leave", code.L("h"), code.L("l"))
	})
	runNesting := RuleConfig(ref.RuleSpec{Rec: true, Body: []ref.Eval{ok(1)}}, ref.RuleSpec{Body: []ref.Eval{ok(1)}})
	runNesting.MaxDepth = 1
	add("rule_run_nesting", runNesting, func(b *code.Builder) {
		b.Do("depth.enter")
		b.LetN([]string{"v1", "ok1"}, code.C("rule.run", code.C(BodyOp, i(1))))
		b.Assert(code.Eq(code.C("depth.current"), i(1)), "a rule on no cycle takes no nesting level")
		b.LetN([]string{"v2", "ok2"}, code.C("rule.run", code.C(BodyOp, i(0))))
		b.Assert(code.BoolC(false), "the nesting limit ends the parse")
	})

	docCfg := RuleConfig(ref.RuleSpec{Body: []ref.Eval{{OK: true, Len: 2, Touch: 5}, {Len: 1, Touch: 1}}},
		ref.RuleSpec{Body: []ref.Eval{{Touch: 3}}})
	docCfg.Document = true
	add("rule_invoke_document", docCfg, func(b *code.Builder) {
		b.SetReg(exec.Pos, i(2))
		b.LetN([]string{"h", "l"}, code.C("doc.enter", pos))
		b.LetN([]string{"v1", "ok1"}, code.C("rule.invoke", rule(0), i(0)))
		b.Assert(code.Eq(code.C("doc.examined"), i(7)), "the body extends the examined input")
		b.LetN([]string{"v2", "ok2"}, code.C("rule.invoke", rule(0), i(0)))
		b.Assert(code.Eq(code.C("doc.examined"), i(7)), "a shorter reach leaves the examined input")
		b.SetReg(exec.Pos, i(6))
		b.LetN([]string{"v3", "ok3"}, code.C("rule.invokePlain", rule(1), i(0)))
		b.Assert(code.Eq(code.C("doc.examined"), i(9)), "a failed plain body extends the examined input")
		b.Assert(code.Eq(code.C(DocStatOp, i(1)), i(3)), "every evaluation counts in the Document")
		b.Do("doc.leave", code.L("h"), code.L("l"))
	})

	// The threshold policy. A parse keeps threshold entries of a threshold rule unless it reads a
	// Document, is in the missing-token mode, or is a stream whose start rule the rule is.
	thr := func(stream bool) ref.Config {
		cfg := RuleConfig(ref.RuleSpec{DocMemo: true, Threshold: true, StreamStart: stream},
			ref.RuleSpec{DocMemo: true, Threshold: true, StoreAll: true}, ref.RuleSpec{DocMemo: true}, ref.RuleSpec{Memo: true, DocMemo: true})
		cfg.Stream = stream
		return cfg
	}
	thresholds := func(b *code.Builder, want ...bool) {
		for k, w := range want {
			var e code.Expr = code.C("rule.threshold", rule(int64(k)))
			if !w {
				e = code.Not(e)
			}
			b.Assert(e, fmt.Sprintf("rule %d: the parse keeps threshold entries of it: %t", k, w))
		}
	}
	add("thr_rules", thr(false), func(b *code.Builder) { thresholds(b, true, true, false, false) })
	add("thr_rules_stream", thr(true), func(b *code.Builder) { thresholds(b, false, true, false, false) })
	document := thr(false)
	document.Document = true
	add("thr_rules_document", document, func(b *code.Builder) { thresholds(b, false, false, false, false) })
	missing := thr(false)
	missing.Missing, missing.MissingRules = true, []bool{false, false, false, false}
	add("thr_rules_missing", missing, func(b *code.Builder) {
		b.Assert(code.C("missing.active"), "the parse is in the missing-token mode")
		thresholds(b, false, false, false, false)
	})

	// What the grammar says of a rule is the same in every parse: whether it is a value-less lexical twin,
	// and whether it is a threshold rule.
	for _, doc := range []bool{false, true} {
		cfg := RuleConfig(ref.RuleSpec{DocMemo: true, Lexical: true}, ref.RuleSpec{DocMemo: true, Lexical: true, Threshold: true},
			ref.RuleSpec{DocMemo: true, Threshold: true}, ref.RuleSpec{DocMemo: true})
		cfg.Document = doc
		add(fmt.Sprint("thr_lexical_document_", doc), cfg, func(b *code.Builder) {
			for k, w := range []struct{ lexical, reaches bool }{{true, false}, {true, true}, {false, true}, {false, false}} {
				for _, x := range []struct {
					op   string
					want bool
				}{{"rule.lexical", w.lexical}, {"rule.reaches", w.reaches}} {
					var e code.Expr = code.C(x.op, rule(int64(k)))
					if !x.want {
						e = code.Not(e)
					}
					b.Assert(e, fmt.Sprintf("rule %d: %s is %t", k, x.op, x.want))
				}
			}
		})
	}
	add("thr_far", thr(false), func(b *code.Builder) {
		for _, c := range []struct {
			start, pos int64
			want       bool
		}{{3, 3, false}, {3, 18, false}, {3, 19, true}, {3, 20, true}, {0, 15, false}, {0, 16, true}, {40, 120, true}} {
			b.SetReg(exec.Pos, i(c.pos))
			var e code.Expr = code.C("thr.far", i(c.start))
			if !c.want {
				e = code.Not(e)
			}
			b.Assert(e, fmt.Sprintf("the position %d is 16 units or more past %d: %t", c.pos, c.start, c.want))
		}
	})

	// An evaluation is long once a repetition that consumed input, or a skip, an operand or an
	// operator part, ends 16 position units or more past its start; thr.enter begins the next one.
	long := func(b *code.Builder, want bool, msg string) {
		var e code.Expr = code.C("thr.long")
		if !want {
			e = code.Not(e)
		}
		b.Assert(e, msg)
	}
	add("thr_long", thr(false), func(b *code.Builder) {
		b.SetReg(exec.Pos, i(3))
		b.Do("thr.enter", rule(0), i(3))
		long(b, false, "an evaluation is not long when it begins")
		b.Do("thr.reach", i(1))
		long(b, false, "nor at its start")
		b.SetReg(exec.Pos, i(18))
		b.Do("thr.reach", i(1))
		long(b, false, "15 units past the start are below the threshold")
		b.SetReg(exec.Pos, i(19))
		b.Do("thr.reach", i(0))
		long(b, false, "a repetition that consumed nothing does not make the evaluation long")
		b.Do("thr.reach", i(1))
		long(b, true, "16 units past the start are the threshold")
		b.SetReg(exec.Pos, i(4))
		b.Do("thr.reach", i(1))
		long(b, true, "a long evaluation stays long")
		b.Do("thr.enter", rule(0), i(19))
		long(b, false, "the next evaluation is not long when it begins")
		b.SetReg(exec.Pos, i(36))
		b.Do("thr.reach", i(5))
		long(b, true, "17 units past the start are past the threshold")
		b.Do("thr.enter", rule(0), i(36))
		b.SetReg(exec.Pos, i(120))
		b.Do("thr.reach", i(0))
		long(b, false, "far past the start, a repetition that consumed nothing still does not count")
		b.Do("thr.reach", i(84))
		long(b, true, "far past the start")
	})
	add("thr_store_all", thr(false), func(b *code.Builder) {
		b.SetReg(exec.Pos, i(7))
		b.Do("thr.enter", rule(1), i(7))
		long(b, true, "every evaluation of a rule that stores them all is long from the beginning")
		b.Do("thr.enter", rule(0), i(7))
		long(b, false, "and that of another rule after it is not")
	})

	// A body makes its evaluation long where a repetition of it stops, and only there: the body of rule 0
	// stops one 16 units past its start, then one 15 units past it, that of rule 2 moves 20 units with no
	// repetition, and that of rule 3 fails after a repetition that reached 16 units.
	bodies := thr(false)
	bodies.RuleSpecs[0].Body = []ref.Eval{{OK: true, Len: 16, Reach: true}, {OK: true, Len: 15, Reach: true}}
	bodies.RuleSpecs[2].Body = []ref.Eval{{OK: true, Len: 20}}
	bodies.RuleSpecs[3].Body = []ref.Eval{{Len: 16, Reach: true}}
	add("thr_bodies", bodies, func(b *code.Builder) {
		eval := func(k, at int64, name string, want bool, msg string) {
			b.SetReg(exec.Pos, i(at))
			b.Do("thr.enter", rule(k), i(at))
			b.LetN([]string{"v" + name, "ok" + name}, code.C("rule.invokePlain", rule(k), i(0)))
			long(b, want, msg)
		}
		eval(0, 2, "1", true, "a repetition of the body that stops at the threshold makes the evaluation long")
		eval(0, 18, "2", false, "one that stops a unit before it does not")
		eval(2, 33, "3", false, "nor does a body that moves past the threshold with no repetition")
		eval(3, 40, "4", true, "the evaluation of a body that fails is long as that of one that succeeds")
		b.Assert(code.Eq(pos, i(40)), "and the failure leaves the position at the start")
	})

	// The start table marks the positions where an entry was stored, and no other.
	add("thr_marks", thr(false), func(b *code.Builder) {
		marked := func(pos int64, want bool) {
			var e code.Expr = code.C("thr.marked", i(pos))
			if !want {
				e = code.Not(e)
			}
			b.Assert(e, fmt.Sprintf("position %d is marked: %t", pos, want))
		}
		marked(5, false)
		marked(0, false)
		b.Do("thr.mark", i(5))
		for _, p := range []int64{4, 6, 0, 37, 69, 1000} {
			marked(p, false)
		}
		marked(5, true)
		b.Do("thr.mark", i(64))
		b.Do("thr.mark", i(200))
		b.Do("thr.mark", i(5))
		b.Do("thr.mark", i(0))
		for _, p := range []int64{0, 5, 64, 200} {
			marked(p, true)
		}
		for _, p := range []int64{1, 31, 32, 63, 65, 127, 128, 199, 201, 232, 264, 4096} {
			marked(p, false)
		}
	})
	return cs
}

// RandomRuleConfig returns the configuration of a randomized case of the rules, drawn with rng:
// RuleRules rules whose properties hold together as a grammar's do (a rule that a parse from scratch
// memoizes, or a leader, a Document memoizes too), with scripts of one to three evaluations.
func RandomRuleConfig(rng *rand.Rand, document bool) ref.Config {
	specs := make([]ref.RuleSpec, RuleRules)
	for k := range specs {
		s := ref.RuleSpec{Memo: rng.IntN(2) == 0, Leader: rng.IntN(4) == 0, Captures: max(rng.Int64N(5)-2, 0),
			Positional: rng.IntN(3) == 0, Rec: rng.IntN(2) == 0}
		s.DocMemo = s.Memo || s.Leader || rng.IntN(2) == 0
		for range 1 + rng.IntN(3) {
			e := ref.Eval{OK: rng.IntN(3) > 0, Len: rng.Int64N(4), Charge: uint64(rng.IntN(3)), Touch: rng.Int64N(6)}
			for range rng.IntN(3) {
				e.Errs = append(e.Errs, rng.Int64N(50))
			}
			for k := range s.Captures {
				if rng.IntN(2) == 0 {
					e.Captures = append(e.Captures, k)
				}
			}
			s.Body = append(s.Body, e)
		}
		specs[k] = s
	}
	cfg := RuleConfig(specs...)
	cfg.Document = document
	cfg.MaxDepth = 1 + rng.Int64N(3)
	if rng.IntN(4) == 0 {
		cfg.Limit = uint64(10 + rng.IntN(40))
	}
	return cfg
}

// RandomRule returns a randomized case of n calls of the operations of the rules, RuleRunOp, depth.enter,
// depth.exit and rec.mark that provided lists, drawn with rng, that meets every precondition, in the parse of RandomRuleConfig. In a
// Document parse the calls run inside a rule call that doc.enter begins, and the case ends by reading
// the statistics of the Document. A case ends at the call that ends the parse.
func RandomRule(name string, rng *rand.Rand, provided []string, n int, document bool) Case {
	m := RuleModule()
	cfg := RandomRuleConfig(rng, document)
	// A target with the missing-token mode runs one parse in three in the mode, whose bodies insert
	// tokens at a few sites and positions, so that they repeat.
	missing := slices.Contains(provided, "missing.mark") && rng.IntN(3) == 0
	if missing {
		cfg.Missing = true
		for k := range cfg.RuleSpecs {
			cfg.MissingRules = append(cfg.MissingRules, rng.IntN(2) == 0)
			for j := range cfg.RuleSpecs[k].Body {
				for range rng.IntN(3) {
					cfg.RuleSpecs[k].Body[j].Missing = append(cfg.RuleSpecs[k].Body[j].Missing,
						ref.MissingInsert{Site: rng.Int64N(3), Pos: rng.Int64N(4), Err: 100 + rng.Int64N(50)})
				}
			}
		}
	}
	mirror := ref.New(cfg)
	regs := map[string]any{exec.Pos: int64(0), exec.Silent: false}
	mirror.UseRegisters(regs)
	var choices []string
	for _, o := range append(append([]string{}, RuleOps...), "rule.invoke", "rule.invoke", "rule.invokePlain", RuleRunOp,
		RuleRunOp, "depth.enter", "depth.exit", "rec.mark", "rec.mark", "missing.mark") {
		if slices.Contains(provided, o) {
			choices = append(choices, o)
		}
	}
	choices = append(choices, "pos")
	f := m.AddFunc(name, nil, nil, ruleFeatures, func(b *code.Builder) {
		if document {
			b.LetN([]string{"h", "l"}, code.C("doc.enter", code.Int(0)))
			mirror.Call(m.Op("doc.enter"), []any{int64(0)})
		}
		if missing {
			b.Assert(code.C("missing.active"), "the parse is in the missing-token mode")
		}
		for calls := 0; calls < n; {
			name := choices[rng.IntN(len(choices))]
			if name == "pos" {
				p := rng.Int64N(10)
				regs[exec.Pos] = p
				b.SetReg(exec.Pos, code.Int(p))
				continue
			}
			o := m.Op(name)
			var args []any
			var exprs []code.Expr
			switch {
			case name == RuleRunOp:
				k := rng.Int64N(RuleRules)
				args, exprs = append(args, ref.BodyRef{Index: k}), append(exprs, code.C(BodyOp, code.Int(k)))
			case len(o.Params) > 0:
				k := rng.Int64N(RuleRules)
				args, exprs = append(args, ref.RuleRef{Index: k}), append(exprs, code.C(RuleOp, code.Int(k)))
			}
			if len(o.Params) > 1 {
				level := rng.Int64N(3)
				args, exprs = append(args, level), append(exprs, code.Int(level))
			}
			if !mirror.Allows(o, args) {
				continue
			}
			calls++
			if len(o.Results) > 0 {
				b.LetN(resultNames(calls, len(o.Results)), code.C(o.Name, exprs...))
			} else {
				b.Do(o.Name, exprs...)
			}
			if interrupts(mirror, o, args) {
				return
			}
		}
		if document {
			b.Let("reused", code.C(DocStatOp, code.Int(0)))
			b.Let("evaluated", code.C(DocStatOp, code.Int(1)))
		}
	})
	return Case{Module: m, Func: f, Config: cfg}
}

// resultNames returns the names of the n results of the call with the number.
func resultNames(call, n int) []string {
	names := make([]string, n)
	for k := range names {
		names[k] = fmt.Sprintf("x%d_%d", call, k)
	}
	return names
}

// interrupts runs the call on the mirror and reports whether it ended the parse. The mirror charges no
// units for the bodies it evaluates (the suite adds an implementation's charges to the model's), so
// that a case may go on past the call where the budget runs out; the run ends there.
func interrupts(mirror *ref.Model, o *code.Op, args []any) (ended bool) {
	defer func() {
		if x := recover(); x != nil {
			if _, ok := x.(code.Interrupt); !ok {
				panic(x)
			}
			ended = true
		}
	}()
	mirror.Call(o, args)
	return false
}
