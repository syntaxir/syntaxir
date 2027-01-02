package conform

import (
	"math/rand/v2"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

func (m modelImpl) Body(index int64) any { return ref.BodyRef{Index: index} }

// ruleMutant breaks one operation of the rules of the model, with the registers at hand.
type ruleMutant struct {
	modelImpl
	cfg  ref.Config
	regs map[string]any
	op   string
	edit func(m *ruleMutant, args []any) []any
}

func (m *ruleMutant) UseRegisters(regs map[string]any) {
	m.regs = regs
	m.Model.UseRegisters(regs)
}

func (m *ruleMutant) Call(o *code.Op, args []any) []any {
	if o.Name == m.op {
		return m.edit(m, args)
	}
	return m.Model.Call(o, args)
}

// spec returns what the configuration says of the rule of the arguments.
func (m *ruleMutant) spec(a []any) ref.RuleSpec {
	if i := a[0].(ref.RuleRef).Index; int(i) < len(m.cfg.RuleSpecs) {
		return m.cfg.RuleSpecs[i]
	}
	return ref.RuleSpec{}
}

func (m *ruleMutant) call(name string, args ...any) []any {
	return m.Model.Call(ruleModule.Op(name), args)
}

var ruleModule = RuleModule()

// ruleSuite is a suite of the rules over the model, broken by mu if it is not nil, and of a target
// whose Document parse takes the call protocol if callMemo.
func ruleSuite(name string, callMemo bool, mu *ruleMutant) Suite {
	return Suite{Name: name, Ops: append(append(append(append(append([]string{RuleRunOp}, RuleOps...), ThrOps...), RuleCaseOps...), DocOps...), append(RuleMissingOps, "budget.charge", "budget.used")...),
		DocCallMemo: callMemo, New: func(c ref.Config) Impl {
			if mu == nil {
				return modelImpl{ref.New(c)}
			}
			b := *mu
			b.modelImpl, b.cfg = modelImpl{ref.New(c)}, c
			return &b
		}}
}

// randomRule returns the randomized case of the rules with the seed: every third parse reads a
// Document.
func randomRule(seed uint64) Case {
	return RandomRule("random", rand.New(rand.NewPCG(seed, 9)), append(append(append([]string{RuleRunOp}, RuleOps...), RuleCaseOps...), RuleMissingOps...), 60, seed%3 == 2)
}

func TestRuleCasesVerify(t *testing.T) {
	if err := code.Verify(RuleCases()[0].Module); err != nil {
		t.Fatal(err)
	}
	for seed := range uint64(3) {
		if err := code.Verify(randomRule(seed).Module); err != nil {
			t.Fatal(err)
		}
	}
}

// ruleFails reports whether some handwritten or randomized case of the rules fails on s.
func ruleFails(s Suite) (handwritten, random bool) {
	for _, c := range RuleCases() {
		if _, err := Run(s, c); err != nil {
			handwritten = true
		}
	}
	for seed := uint64(0); seed < 300 && !random; seed++ {
		_, err := Run(s, randomRule(seed))
		random = err != nil
	}
	return handwritten, random
}

// TestModelPassesRuleCases checks the cases of the rules against the contract as the model states it.
func TestModelPassesRuleCases(t *testing.T) {
	for _, callMemo := range []bool{false, true} {
		s := ruleSuite("model", callMemo, nil)
		for _, c := range RuleCases() {
			if skipped, err := Run(s, c); err != nil || skipped {
				t.Errorf("%s: skipped %v, %v", c.Func.Name, skipped, err)
			}
		}
		for seed := range uint64(300) {
			if _, err := Run(s, randomRule(seed)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TestRandomRuleCasesUseTheOperations checks that randomized cases exercise every operation of the
// rules, in parses with and without a Document.
func TestRandomRuleCasesUseTheOperations(t *testing.T) {
	counts := map[string]int{}
	for seed := range uint64(300) {
		walkCalls(randomRule(seed).Func.Body, func(x *code.Call) { counts[x.Callee]++ })
	}
	for _, name := range append([]string{RuleRunOp}, RuleOps...) {
		if counts[name] < 100 {
			t.Errorf("randomized cases call %s %d times", name, counts[name])
		}
	}
}

// TestDocCallMemoDiffers checks that the cases tell the two meanings of rule.memo in a Document parse
// apart: the model of either kind of target fails the suite of the other.
func TestDocCallMemoDiffers(t *testing.T) {
	for _, callMemo := range []bool{false, true} {
		s := Suite{Name: "other", Ops: append(append(append([]string{RuleRunOp}, RuleOps...), RuleCaseOps...), DocOps...), DocCallMemo: callMemo, New: func(c ref.Config) Impl {
			c.DocCallMemo = !callMemo
			return modelImpl{ref.New(c)}
		}}
		if handwritten, random := ruleFails(s); !handwritten || !random {
			t.Errorf("the other meaning passes (call memo %v): handwritten %v, random %v", callMemo, handwritten, random)
		}
	}
}

// sharedValue is the one value of a broken model that makes the same value for every match.
var sharedValue = &ref.RuleValue{Rule: -1}

// ruleMutants are broken models of the rules, the negative control of their cases.
func ruleMutants() map[string]*ruleMutant {
	flip := func(op string) *ruleMutant {
		return &ruleMutant{op: op, edit: func(m *ruleMutant, a []any) []any { return []any{!m.call(op, a...)[0].(bool)} }}
	}
	pos := func(m *ruleMutant) int64 { return m.regs[exec.Pos].(int64) }
	return map[string]*ruleMutant{
		"memo is negated":        flip("rule.memo"),
		"leader is negated":      flip("rule.leader"),
		"plain is negated":       flip("rule.plain"),
		"docMemo is negated":     flip("rule.docMemo"),
		"positional is negated":  flip("rule.positional"),
		"docOnlyMemo is negated": flip("rule.docOnlyMemo"),
		"docOnlyMemo counts leaders": {op: "rule.docOnlyMemo", edit: func(m *ruleMutant, a []any) []any {
			return []any{m.call("rule.docMemo", a...)[0].(bool) && !m.call("rule.memo", a...)[0].(bool)}
		}},
		"id is one more": {op: "rule.id", edit: func(m *ruleMutant, a []any) []any {
			return []any{m.call("rule.id", a...)[0].(int64) + 1}
		}},
		"seen is the rule's identifier": {op: "rule.seen", edit: func(m *ruleMutant, a []any) []any {
			return []any{m.call("rule.id", a...)[0].(int64)}
		}},
		"seen counts leaders": {op: "rule.seen", edit: func(m *ruleMutant, a []any) []any {
			if !m.spec(a).Memo {
				return []any{int64(-1)}
			}
			n := int64(0)
			for _, s := range m.cfg.RuleSpecs[:a[0].(ref.RuleRef).Index] {
				if s.Memo {
					n++
				}
			}
			return []any{n}
		}},
		"defers is negated": {op: "seen.defers", edit: func(m *ruleMutant, a []any) []any {
			return []any{!m.call("seen.defers")[0].(bool)}
		}},
		"invoke evaluates at level 0": {op: "rule.invoke", edit: func(m *ruleMutant, a []any) []any {
			return m.call("rule.invoke", a[0], int64(0))
		}},
		"invoke stays at the start of a match": {op: "rule.invoke", edit: func(m *ruleMutant, a []any) []any {
			start := pos(m)
			r := m.call("rule.invoke", a...)
			m.regs[exec.Pos] = start
			return r
		}},
		"invoke drops the errors of a failure": {op: "rule.invoke", edit: func(m *ruleMutant, a []any) []any {
			mark := m.call("rec.mark")[0]
			r := m.call("rule.invoke", a...)
			if !r[1].(bool) {
				m.call("rec.truncate", mark)
			}
			return r
		}},
		"invoke takes a nesting level for every rule": {op: "rule.invoke", edit: func(m *ruleMutant, a []any) []any {
			m.call("depth.enter")
			r := m.call("rule.invoke", a...)
			m.call("depth.exit")
			return r
		}},
		"invoke counts two evaluations": {op: "rule.invoke", edit: func(m *ruleMutant, a []any) []any {
			r := m.call("rule.invoke", a...)
			if m.call("doc.active")[0].(bool) {
				m.CountEvaluation()
			}
			return r
		}},
		"invoke makes one value for every match": {op: "rule.invoke", edit: func(m *ruleMutant, a []any) []any {
			r := m.call("rule.invoke", a...)
			if r[1].(bool) {
				r[0] = sharedValue
			}
			return r
		}},
		// The rules that can insert a missing token are memoized as in a parse outside the mode.
		"memo ignores the missing-token mode": {op: "rule.memo", edit: func(m *ruleMutant, a []any) []any {
			s := m.spec(a)
			return []any{s.Memo || m.cfg.DocCallMemo && m.cfg.Document && s.DocMemo}
		}},
		"docOnlyMemo ignores the missing-token mode": {op: "rule.docOnlyMemo", edit: func(m *ruleMutant, a []any) []any {
			s := m.spec(a)
			return []any{s.DocMemo && !s.Memo && !s.Leader && (!m.cfg.DocCallMemo || m.cfg.Document)}
		}},
		"invokePlain leaves the tokens of a failure": {op: "rule.invokePlain", edit: func(m *ruleMutant, a []any) []any {
			start, mark := pos(m), m.call("rec.mark")[0]
			r := m.call("rule.invoke", a...)
			if !r[1].(bool) {
				m.regs[exec.Pos] = start
				m.call("rec.truncate", mark)
			}
			return r
		}},
		"invokePlain keeps the position of a failure": {op: "rule.invokePlain", edit: func(m *ruleMutant, a []any) []any {
			return m.call("rule.invoke", a...)
		}},
		"invokePlain keeps the errors of a failure": {op: "rule.invokePlain", edit: func(m *ruleMutant, a []any) []any {
			start := pos(m)
			r := m.call("rule.invoke", a...)
			if !r[1].(bool) {
				m.regs[exec.Pos] = start
			}
			return r
		}},
		"run stays at the start of a match": {op: RuleRunOp, edit: func(m *ruleMutant, a []any) []any {
			start := pos(m)
			r := m.call(RuleRunOp, a...)
			if r[1].(bool) {
				m.regs[exec.Pos] = start
			}
			return r
		}},
		"run drops the errors of a failure": {op: RuleRunOp, edit: func(m *ruleMutant, a []any) []any {
			mark := m.call("rec.mark")[0]
			r := m.call(RuleRunOp, a...)
			if !r[1].(bool) {
				m.call("rec.truncate", mark)
			}
			return r
		}},
		"run takes a nesting level for every rule": {op: RuleRunOp, edit: func(m *ruleMutant, a []any) []any {
			m.call("depth.enter")
			r := m.call(RuleRunOp, a...)
			m.call("depth.exit")
			return r
		}},
		"run counts the evaluation": {op: RuleRunOp, edit: func(m *ruleMutant, a []any) []any {
			r := m.call(RuleRunOp, a...)
			if m.call("doc.active")[0].(bool) {
				m.CountEvaluation()
			}
			return r
		}},
		"run makes one value for every match": {op: RuleRunOp, edit: func(m *ruleMutant, a []any) []any {
			r := m.call(RuleRunOp, a...)
			if r[1].(bool) {
				r[0] = sharedValue
			}
			return r
		}},
	}
}

// TestRuleMutantsFail is the negative control of the cases of the rules: each broken model fails a
// handwritten or a randomized case.
func TestRuleMutantsFail(t *testing.T) {
	for name, mu := range ruleMutants() {
		t.Run(name, func(t *testing.T) {
			handwritten, random := ruleFails(ruleSuite(name, false, mu))
			if !handwritten {
				t.Error("no handwritten case detected the mutant")
			}
			if !random {
				t.Error("no randomized case detected the mutant")
			}
		})
	}
}

// TestSeenDefersStreamMutantFails is the negative control of seen.defers in a stream parse: the model
// that defers memoization in a stream parse fails a handwritten case. Randomized cases parse no stream,
// whose input the operations of the bodies would read on a target.
func TestSeenDefersStreamMutantFails(t *testing.T) {
	mu := &ruleMutant{op: "seen.defers", edit: func(m *ruleMutant, a []any) []any { return []any{!m.cfg.Document} }}
	if handwritten, _ := ruleFails(ruleSuite("seen.defers ignores streams", false, mu)); !handwritten {
		t.Error("no handwritten case detected the mutant")
	}
}

// TestRuleCallOrderMutantFails is the negative control of the order of the limits in a call: the model
// that takes the nesting level before the unit of the call fails a handwritten case. Randomized cases
// charge the budget only through a metered implementation, which the model is not.
func TestRuleCallOrderMutantFails(t *testing.T) {
	for _, op := range []string{"rule.invoke", "rule.invokePlain"} {
		mu := &ruleMutant{op: op, edit: func(m *ruleMutant, a []any) []any {
			if m.spec(a).Rec && m.call("depth.current")[0].(int64) >= m.cfg.MaxDepth {
				panic(code.Interrupt{Reason: "nesting"})
			}
			return m.call(op, a...)
		}}
		if handwritten, _ := ruleFails(ruleSuite(op+" takes the nesting level first", false, mu)); !handwritten {
			t.Errorf("%s: no handwritten case detected the mutant", op)
		}
	}
}

// thrMutants are broken models of the threshold policy, the negative control of its cases.
func thrMutants() map[string]*ruleMutant {
	pos := func(m *ruleMutant) int64 { return m.regs[exec.Pos].(int64) }
	// reach runs thr.reach with n at the position at, and restores the position.
	reach := func(m *ruleMutant, n, at int64) []any {
		old := pos(m)
		m.regs[exec.Pos] = at
		m.call("thr.reach", n)
		m.regs[exec.Pos] = old
		return nil
	}
	return map[string]*ruleMutant{
		"threshold ignores the kind of parse": {op: "rule.threshold", edit: func(m *ruleMutant, a []any) []any {
			return []any{m.spec(a).Threshold}
		}},
		"threshold ignores the stream's start rule": {op: "rule.threshold", edit: func(m *ruleMutant, a []any) []any {
			return []any{m.spec(a).Threshold && !m.cfg.Document && !m.cfg.Missing}
		}},
		"threshold counts every rule": {op: "rule.threshold", edit: func(m *ruleMutant, a []any) []any {
			return []any{!m.cfg.Document && !m.cfg.Missing}
		}},
		"reach counts empty repetitions": {op: "thr.reach", edit: func(m *ruleMutant, a []any) []any {
			return reach(m, 1, pos(m))
		}},
		"reach is long one unit early": {op: "thr.reach", edit: func(m *ruleMutant, a []any) []any {
			return reach(m, a[0].(int64), pos(m)+1)
		}},
		"reach is long one unit late": {op: "thr.reach", edit: func(m *ruleMutant, a []any) []any {
			return reach(m, a[0].(int64), pos(m)-1)
		}},
		"reach never makes long": {op: "thr.reach", edit: func(m *ruleMutant, a []any) []any { return nil }},
		"enter keeps the last evaluation": {op: "thr.enter", edit: func(m *ruleMutant, a []any) []any {
			if m.call("thr.long")[0].(bool) {
				return nil
			}
			return m.call("thr.enter", a...)
		}},
		"enter ignores the rule that stores all": {op: "thr.enter", edit: func(m *ruleMutant, a []any) []any {
			return m.call("thr.enter", ref.RuleRef{Index: 0}, a[1])
		}},
		"far is long one unit early": {op: "thr.far", edit: func(m *ruleMutant, a []any) []any {
			return m.call("thr.far", a[0].(int64)-1)
		}},
		"far is long one unit late": {op: "thr.far", edit: func(m *ruleMutant, a []any) []any {
			return m.call("thr.far", a[0].(int64)+1)
		}},
		"lexical holds in a Document only": {op: "rule.lexical", edit: func(m *ruleMutant, a []any) []any {
			return []any{m.spec(a).Lexical && m.cfg.Document}
		}},
		"reaches holds only where the parse keeps threshold entries": {op: "rule.reaches", edit: func(m *ruleMutant, a []any) []any {
			return m.call("rule.threshold", a...)
		}},
		"long is negated": {op: "thr.long", edit: func(m *ruleMutant, a []any) []any {
			return []any{!m.call("thr.long")[0].(bool)}
		}},
		"mark marks the next position": {op: "thr.mark", edit: func(m *ruleMutant, a []any) []any {
			return m.call("thr.mark", a[0].(int64)+1)
		}},
		"mark marks nothing": {op: "thr.mark", edit: func(m *ruleMutant, a []any) []any { return nil }},
		"marked reads by the word": {op: "thr.marked", edit: func(m *ruleMutant, a []any) []any {
			for p := a[0].(int64) &^ 31; p < a[0].(int64)&^31+32; p++ {
				if m.call("thr.marked", p)[0].(bool) {
					return []any{true}
				}
			}
			return []any{false}
		}},
		"marked wraps at a word": {op: "thr.marked", edit: func(m *ruleMutant, a []any) []any {
			return []any{m.call("thr.marked", a[0].(int64)&63)[0].(bool) || m.call("thr.marked", a[0])[0].(bool)}
		}},
	}
}

// TestThrMutantsFail is the negative control of the cases of the threshold policy: each broken model
// fails a handwritten case. The randomized cases of the rules call none of its operations.
func TestThrMutantsFail(t *testing.T) {
	for name, mu := range thrMutants() {
		t.Run(name, func(t *testing.T) {
			if handwritten, _ := ruleFails(ruleSuite(name, false, mu)); !handwritten {
				t.Error("no handwritten case detected the mutant")
			}
		})
	}
}

// TestThrCasesCallTheOperations checks that the handwritten cases of the rules call every operation of
// the threshold policy.
func TestThrCasesCallTheOperations(t *testing.T) {
	called := map[string]bool{}
	for _, c := range RuleCases() {
		walkCalls(c.Func.Body, func(call *code.Call) { called[call.Callee] = true })
	}
	for _, o := range ThrOps {
		if !called[o] {
			t.Errorf("no case calls %s", o)
		}
	}
}
