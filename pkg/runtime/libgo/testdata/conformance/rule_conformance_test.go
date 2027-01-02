package libgo

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The operations of the rules of the node library under conformance: every operation runs through its
// binding in rule_bind_exec_test.go, which the test that copies the library prints with the library's
// printer, so that the suite runs the code that the library's compositions run. The rules of a case are
// rules of the library whose bodies run the scripts of ref.RuleSpec with the library's own operations
// (scriptRules), so that an evaluation does to the parser what the model's does to the model.

// ruleMachine binds the operations of the rules of the library, and the doc operations through
// docMachine.
type ruleMachine struct {
	*docMachine
	specs []ref.RuleSpec
	regs  map[string]any
	evals map[int64]int64
	log   []string
}

// ruleOps is the module of the operations that the scripts of bodies call.
var ruleOps = conform.RuleModule()

func newRuleMachine(cfg ref.Config, controlled bool) conform.Impl {
	var base *rtMachine
	switch r := newRTMachine(cfg, controlled, false, false).(type) {
	case *rtMachine:
		base = r
	case meteredRT:
		base = r.rtMachine
	}
	if cfg.Document {
		base.p.Document = &documentState{}
	}
	if cfg.Stream {
		// The cases of a stream parse read only seen.defers and the rules' descriptors.
		base.p.Stream = &streamInput{}
	}
	thresholdInput(base.p, cfg)
	base.p.track = cfg.Document || cfg.Observed
	base.p.setDeferMemo()
	if cfg.Missing {
		base.p.missing = &missingState{limit: 1 << 30}
	}
	m := &ruleMachine{docMachine: &docMachine{rtMachine: base}, specs: cfg.RuleSpecs, evals: map[int64]int64{}}
	scriptRules(base.env.rules, cfg, m.evaluate)
	if controlled {
		return meteredRule{m}
	}
	return m
}

// thresholdInput gives the parser of a case with a threshold rule what the threshold policy reads of
// the input. The library tells a long evaluation by the characters between two offsets, which the
// scripts do not examine, so the parser reads an input of one-byte characters longer than every
// position that a case reaches, in which an offset is a position as in the model. The start rule of a
// stream parse is that of the configuration.
func thresholdInput(p *Parser, cfg ref.Config) {
	if !slices.ContainsFunc(cfg.RuleSpecs, func(s ref.RuleSpec) bool { return s.Threshold }) {
		return
	}
	if p.Stream == nil {
		p.setSource(strings.Repeat("x", 1<<10), sxirinput.CodePoints)
		return
	}
	p.Stream.start = slices.IndexFunc(cfg.RuleSpecs, func(s ref.RuleSpec) bool { return s.StreamStart })
}

type meteredRule struct{ *ruleMachine }

func (m meteredRule) Used() uint64 { return m.p.Units }

// scriptRules gives the rules of cfg.RuleVars the properties of cfg.RuleSpecs, and bodies that run eval.
func scriptRules(rules []*Rule, cfg ref.Config, eval func(index int64, p *Parser, min int) (*valueimpl.Node, bool)) {
	for i, r := range rules {
		var s ref.RuleSpec
		if i < len(cfg.RuleSpecs) {
			s = cfg.RuleSpecs[i]
		}
		r.Id, r.Name = i, ref.RuleName(int64(i))
		r.Memo, r.DocMemo, r.Leader, r.Positional, r.Rec = s.Memo, s.DocMemo, s.Leader, s.Positional, s.Rec
		r.Threshold, r.StoreAll, r.Lexical = s.Threshold, s.StoreAll, s.Lexical
		r.Missing = i < len(cfg.MissingRules) && cfg.MissingRules[i]
		r.Seen = int(ref.SeenIndex(cfg.RuleSpecs, int64(i)))
		r.Scope = nil
		for k := range s.Captures {
			r.Scope = append(r.Scope, ref.CaptureName(k))
		}
		// Every other rule's value is the tuple of the body's one element, as a sequence's is, so that
		// the suite also holds the shaping of a value to the cost of the call.
		r.Value = Shaper{}
		if i%2 == 1 {
			r.Value = Shaper{K: 1, Tuple: true}
		}
		index := int64(i)
		r.Body = func(p *Parser, min int) (*valueimpl.Node, bool) { return eval(index, p, min) }
	}
}

// evaluate runs the next evaluation of the script of the rule with the index on the library.
func (m *ruleMachine) evaluate(index int64, p *Parser, level int) (*valueimpl.Node, bool) {
	var e ref.Eval
	if s := m.spec(index); len(s.Body) > 0 {
		e = s.Body[min(m.evals[index], int64(len(s.Body)-1))]
	}
	m.evals[index]++
	start := p.Pos
	m.log = append(m.log, fmt.Sprintf("body %s level=%d pos=%d", ref.RuleName(index), level, start))
	if e.Charge > 0 {
		m.rtMachine.Call(ruleOps.Op("budget.charge"), []any{e.Charge})
	}
	for _, id := range e.Errs {
		m.rtMachine.Call(ruleOps.Op("rec.push"), []any{m.Err(id)})
	}
	m.insertScripted(p, e, start)
	if e.Touch > 0 {
		p.confDocTouch(start + int(e.Touch))
	}
	for _, k := range e.Captures {
		p.Frame.Vals[k] = nodeOfData(&Data{})
	}
	p.Pos = start + int(e.Len)
	if e.Reach {
		p.ThrReach(1)
	}
	if !e.OK {
		return nil, false
	}
	return nodeOfData(new(valueimpl.NewData(valueimpl.SeqKind, 0, 0, valueimpl.FlagFresh))), true
}

// insertScripted inserts the missing tokens of the evaluation e in a parse in the missing-token mode, as
// the grammar's code of a missing-token literal does, which charges nothing of the body's script: each
// token whose site has not inserted for the activation that began at act at its position on the path
// is put on the path, with its error recovered.
func (m *rtMachine) insertScripted(p *Parser, e ref.Eval, act int) {
	if !p.Inserting() {
		return
	}
	for _, t := range e.Missing {
		err := m.Err(t.Err).(*sxirvalue.SyntaxError)
		if p.installMissing(missingToken{site: int(t.Site), act: act, pos: int(t.Pos), err: err}, true) {
			p.PushRecovered(err)
		}
	}
}

func (m *ruleMachine) spec(index int64) ref.RuleSpec {
	if int(index) < len(m.specs) {
		return m.specs[index]
	}
	return ref.RuleSpec{}
}

// UseRegisters hands the machine the registers of the run: the operations of the rules read and move
// the position.
func (m *ruleMachine) UseRegisters(regs map[string]any) { m.regs = regs }

func (m *ruleMachine) Observe(component string) []string {
	if component != exec.Rules {
		return nil
	}
	return append([]string{}, m.log...)
}

func (m *ruleMachine) Call(o *code.Op, args []any) (res []any) {
	defer interrupted()
	p := m.p
	rule := func() *Rule { return args[0].(*Rule) }
	invoke := func(f func(r *Rule, min int) (*valueimpl.Node, bool)) []any {
		p.Pos = int(m.regs[exec.Pos].(int64))
		defer func() { m.regs[exec.Pos] = int64(p.Pos) }()
		v, ok := f(rule(), int(args[1].(int64)))
		return []any{v, ok}
	}
	switch o.Name {
	case "rule.memo":
		return []any{p.confRuleMemo(rule())}
	case "rule.leader":
		return []any{p.confRuleLeader(rule())}
	case "rule.plain":
		return []any{p.confRulePlain(rule())}
	case "rule.docMemo":
		return []any{p.confRuleDocMemo(rule())}
	case "rule.docOnlyMemo":
		return []any{p.confRuleDocOnlyMemo(rule())}
	case "rule.positional":
		return []any{p.confRulePositional(rule())}
	case "rule.id":
		return []any{int64(p.confRuleId(rule()))}
	case "rule.seen":
		return []any{int64(p.confRuleSeen(rule()))}
	case "seen.defers":
		return []any{p.confSeenDefers()}
	case "rule.invoke":
		return invoke(p.confRuleInvoke)
	case "rule.invokePlain":
		return invoke(p.confRuleInvokePlain)
	case "depth.enter":
		p.Depth++
		if p.Depth > p.MaxDepth {
			p.TooDeep()
		}
		return nil
	case "depth.exit":
		p.Depth--
		return nil
	case "depth.current":
		return []any{int64(p.Depth)}
	case "missing.active":
		return []any{p.confMissingActive()}
	case "missing.mark":
		return []any{int64(p.confMissingMark())}
	case "rule.threshold":
		return []any{p.confRuleThreshold(rule())}
	case "thr.enter":
		p.confThrEnter(rule(), int(args[1].(int64)))
		return nil
	case "thr.reach":
		p.Pos = int(m.regs[exec.Pos].(int64))
		p.confThrReach(int(args[0].(int64)))
		return nil
	case "thr.long":
		return []any{p.confThrLong()}
	case "rule.lexical":
		return []any{p.confRuleLexical(rule())}
	case "rule.reaches":
		return []any{p.confRuleReaches(rule())}
	case "thr.far":
		p.Pos = int(m.regs[exec.Pos].(int64))
		return []any{p.confThrFar(int(args[0].(int64)))}
	case "thr.marked":
		return []any{p.confThrMarked(int(args[0].(int64)))}
	case "thr.mark":
		p.confThrMark(int(args[0].(int64)))
		return nil
	}
	return m.docMachine.Call(o, args)
}

// ruleLibOps are the operations of the rules that the library provides, with the doc operations.
var ruleLibOps = append([]string{"rule.memo", "rule.leader", "rule.plain", "rule.docMemo", "rule.docOnlyMemo",
	"rule.positional", "rule.id", "rule.seen", "rule.invoke", "rule.invokePlain", "seen.defers", "depth.enter", "depth.exit", "depth.current",
	"rec.mark", "rec.truncate", "missing.active", "missing.mark",
	"rule.threshold", "rule.lexical", "rule.reaches", "thr.enter", "thr.reach", "thr.long", "thr.far", "thr.marked", "thr.mark"}, conform.DocOps...)

// ruleSuites are the suites of the library's operations of the rules. The controlled suite checks the
// charges against the cost bounds, but not to the unit: the library's call charges the unit of a call
// before it invokes the rule, so that rule.invoke and rule.invokePlain charge one unit less than their
// cost, and a call that reaches them has paid its unit (conform.Suite.CallUnitBefore).
func ruleSuites() []conform.Suite {
	s := conform.Suite{Name: "node library rules", Ops: ruleLibOps, CallUnitBefore: true,
		New: func(c ref.Config) conform.Impl { return newRuleMachine(c, false) }}
	controlled := s
	controlled.Name = "node library rules, controlled"
	controlled.Ops = append(slices.Clone(ruleLibOps), rtBudgetOps...)
	controlled.New = func(c ref.Config) conform.Impl { return newRuleMachine(c, true) }
	return []conform.Suite{s, controlled}
}

// ruleConformanceFailures runs the handwritten cases of the rules and seeds randomized cases of n calls
// on s, and returns the failures and the number of cases that ran.
func ruleConformanceFailures(s conform.Suite, seeds, n int) (fails []error, ran int) {
	run := func(c conform.Case) bool {
		skipped, err := conform.Run(s, c)
		if !skipped {
			ran++
		}
		if err != nil {
			fails = append(fails, err)
		}
		return !skipped
	}
	for _, c := range conform.RuleCases() {
		run(c)
	}
	// Seeds are drawn until seeds randomized cases ran, since a suite skips the cases it does not
	// support, such as the Document cases of a suite without Documents (Suite.NoDocument).
	for seed, random := 0, 0; random < seeds && seed < 4*seeds; seed++ {
		rng := rand.New(rand.NewPCG(uint64(seed), 68))
		if run(conform.RandomRule(fmt.Sprint("random_", seed), rng, s.Ops, n, seed%3 == 2)) {
			random++
		}
	}
	return fails, ran
}

func TestExecConformanceRule(t *testing.T) {
	seeds := 300
	if testing.Short() {
		seeds = 30
	}
	for _, s := range ruleSuites() {
		fails, ran := ruleConformanceFailures(s, seeds, 60)
		if ran < seeds {
			t.Fatalf("%s: only %d cases ran", s.Name, ran)
		}
		for _, err := range fails {
			t.Error(err)
		}
	}
}

// TestExecConformanceRuleDetectsBrokenLib is the negative control: the library with one operation of
// the rules broken, as a wrong line of its printed code would break it, fails the suite.
func TestExecConformanceRuleDetectsBrokenLib(t *testing.T) {
	variants := map[string]func(m *ruleMachine, args []any) []any{
		"rule.memo reports the Document's": func(m *ruleMachine, args []any) []any { return []any{args[0].(*Rule).DocMemo} },
		"rule.plain is true":               func(m *ruleMachine, args []any) []any { return []any{true} },
		"rule.threshold ignores the kind of parse": func(m *ruleMachine, args []any) []any {
			return []any{args[0].(*Rule).Threshold}
		},
		"thr.enter ignores the rule that stores all": func(m *ruleMachine, args []any) []any {
			r := *args[0].(*Rule)
			r.StoreAll = false
			m.p.confThrEnter(&r, int(args[1].(int64)))
			return nil
		},
		"thr.reach counts empty repetitions": func(m *ruleMachine, args []any) []any {
			m.p.Pos = int(m.regs[exec.Pos].(int64))
			m.p.confThrReach(1)
			return nil
		},
		"thr.reach is long one unit late": func(m *ruleMachine, args []any) []any {
			m.p.Pos = int(m.regs[exec.Pos].(int64)) - 1
			m.p.confThrReach(int(args[0].(int64)))
			return nil
		},
		"thr.far is long one unit late": func(m *ruleMachine, args []any) []any {
			m.p.Pos = int(m.regs[exec.Pos].(int64)) - 1
			return []any{m.p.confThrFar(int(args[0].(int64)))}
		},
		"rule.lexical is false": func(m *ruleMachine, args []any) []any { return []any{false} },
		"rule.reaches holds only where the parse keeps threshold entries": func(m *ruleMachine, args []any) []any {
			return []any{m.p.confRuleThreshold(args[0].(*Rule))}
		},
		"thr.long is negated": func(m *ruleMachine, args []any) []any { return []any{!m.p.confThrLong()} },
		"thr.marked reads by the word": func(m *ruleMachine, args []any) []any {
			pos := int(args[0].(int64))
			for at := pos &^ 63; at <= pos|63; at++ {
				if m.p.confThrMarked(at) {
					return []any{true}
				}
			}
			return []any{false}
		},
		"thr.mark marks the next position": func(m *ruleMachine, args []any) []any {
			m.p.confThrMark(int(args[0].(int64)) + 1)
			return nil
		},
		"rule.docOnlyMemo counts leaders": func(m *ruleMachine, args []any) []any {
			r := args[0].(*Rule)
			return []any{r.DocMemo && !r.Memo}
		},
		"rule.memo memoizes in the missing-token mode": func(m *ruleMachine, args []any) []any { return []any{args[0].(*Rule).Memo} },
		"rule.docOnlyMemo counts the rules that insert tokens": func(m *ruleMachine, args []any) []any {
			r := args[0].(*Rule)
			return []any{r.DocMemo && !r.Memo && !r.Leader}
		},
		"rule.id is the index of the rule after it": func(m *ruleMachine, args []any) []any {
			return []any{int64(args[0].(*Rule).Id + 1)}
		},
		"rule.seen is the rule's index": func(m *ruleMachine, args []any) []any {
			return []any{int64(args[0].(*Rule).Id)}
		},
		"seen.defers ignores the Document": func(m *ruleMachine, args []any) []any { return []any{m.p.Stream == nil} },
		"seen.defers ignores streams":      func(m *ruleMachine, args []any) []any { return []any{m.p.Document == nil} },
		"rule.invoke runs the body without its own frame": func(m *ruleMachine, args []any) []any {
			p := m.p
			p.Pos = int(m.regs[exec.Pos].(int64))
			v, ok := p.invokePlainBody(args[0].(*Rule), int(args[1].(int64)))
			m.regs[exec.Pos] = int64(p.Pos)
			return []any{v, ok}
		},
		"rule.invokePlain keeps the errors of a failure": func(m *ruleMachine, args []any) []any {
			p := m.p
			start := int(m.regs[exec.Pos].(int64))
			p.Pos = start
			v, ok := p.invoke(args[0].(*Rule), int(args[1].(int64)))
			if !ok {
				p.Pos = start
			}
			m.regs[exec.Pos] = int64(p.Pos)
			return []any{v, ok}
		},
	}
	for name, v := range variants {
		t.Run(name, func(t *testing.T) {
			op := strings.Fields(name)[0]
			s := ruleSuites()[0]
			s.Name = name
			s.New = func(c ref.Config) conform.Impl { return brokenRule{newRuleMachine(c, false).(*ruleMachine), op, v} }
			if fails, _ := ruleConformanceFailures(s, 100, 60); len(fails) == 0 {
				t.Fatal("no case detected the broken library")
			}
		})
	}
}

// TestExecConformanceRuleDetectsCharges is the negative control of the charges: the library whose
// rule.seen or seen.defers charges a unit fails the controlled suite on the bound.
func TestExecConformanceRuleDetectsCharges(t *testing.T) {
	variants := map[string]func(m *ruleMachine, args []any) []any{
		"rule.seen charges a unit": func(m *ruleMachine, args []any) []any {
			m.p.unitsSized(1)
			return []any{int64(m.p.confRuleSeen(args[0].(*Rule)))}
		},
		"seen.defers charges a unit": func(m *ruleMachine, args []any) []any {
			m.p.unitsSized(1)
			return []any{m.p.confSeenDefers()}
		},
	}
	for name, v := range variants {
		t.Run(name, func(t *testing.T) {
			op := strings.Fields(name)[0]
			s := ruleSuites()[1]
			s.Name = name
			s.New = func(c ref.Config) conform.Impl {
				return meteredBrokenRule{brokenRule{newRuleMachine(c, true).(meteredRule).ruleMachine, op, v}}
			}
			fails, _ := ruleConformanceFailures(s, 30, 60)
			if len(fails) == 0 {
				t.Fatal("no case detected the charge")
			}
			if msg := fails[0].Error(); !strings.Contains(msg, "more than the bound") {
				t.Fatalf("the first failure is not the charge: %s", msg)
			}
		})
	}
}

type meteredBrokenRule struct{ brokenRule }

func (m meteredBrokenRule) Used() uint64 { return m.p.Units }

// brokenRule is the library with one operation of the rules replaced.
type brokenRule struct {
	*ruleMachine
	op   string
	call func(m *ruleMachine, args []any) []any
}

func (b brokenRule) Call(o *code.Op, args []any) (res []any) {
	if o.Name == b.op {
		defer interrupted()
		return b.call(b.ruleMachine, args)
	}
	return b.ruleMachine.Call(o, args)
}
