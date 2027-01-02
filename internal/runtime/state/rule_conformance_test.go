package state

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
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The engine's operations of the rules under conformance: every operation runs through its binding in
// rule_bind_exec_test.go, which the engine's printer prints from the operation, so that the suite runs
// the code that the engine's compositions run. The rules of a case are rules of the engine whose bodies
// run the scripts of ref.RuleSpec with the engine's own operations (scriptRules), so that an evaluation
// does to the parser what the model's does to the model.

// ruleMachine binds the operations of the rules of the engine, and the doc operations through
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
	em := newEngineMachine(cfg, controlled, false)
	var base *engineMachine
	switch e := em.(type) {
	case *engineMachine:
		base = e
	case meteredEngine:
		base = e.engineMachine
	}
	base.p.MemoAll = cfg.Document
	// As the parses of a Document and of a stream set it.
	base.p.DeferMemo = !cfg.Document && !cfg.Stream
	if cfg.Missing {
		base.p.StartMissing(1 << 30)
	}
	// Making a rule's value reads the program, which these rules have no other use for.
	base.p.Prog = &SharedProgram{staticProgram: &staticProgram{}}
	m := &ruleMachine{docMachine: &docMachine{base}, specs: cfg.RuleSpecs, evals: map[int64]int64{}}
	scriptRules(base.envRules, cfg, m.evaluate)
	for i, r := range base.envRules {
		r.Missing = i < len(cfg.MissingRules) && cfg.MissingRules[i]
	}
	// The start rule of a stream parse, of which the parse keeps no threshold entry.
	for i, spec := range cfg.RuleSpecs {
		if cfg.Stream && spec.StreamStart {
			base.p.Input.Stream, base.p.StreamID = true, i
		}
	}
	if controlled {
		return meteredRule{m}
	}
	return m
}

type meteredRule struct{ *ruleMachine }

func (m meteredRule) Used() uint64 { return m.p.Control.Used }

// scriptRules gives the rules of cfg.RuleVars the properties of cfg.RuleSpecs, and bodies that run eval.
func scriptRules(rules []*Rule, cfg ref.Config, eval func(index int64, p *Parser, min int) (*valueimpl.Node, bool)) {
	for i, r := range rules {
		var s ref.RuleSpec
		if i < len(cfg.RuleSpecs) {
			s = cfg.RuleSpecs[i]
		}
		r.ID, r.Name = i, ref.RuleName(int64(i))
		// The engine marks a rule that some parse memoizes; one that a parse from scratch does not is
		// transient.
		r.Memo, r.Transient = s.Memo || s.DocMemo, !s.Memo
		r.Leader, r.Positional, r.Rec = s.Leader, s.Positional, s.Rec
		r.Threshold, r.StoreAll, r.Lexical = s.Threshold, s.StoreAll, s.Lexical
		r.Seen = int(ref.SeenIndex(cfg.RuleSpecs, int64(i)))
		r.Scope = &program.Scope{}
		for k := range s.Captures {
			r.Scope.Names = append(r.Scope.Names, ref.CaptureName(k))
		}
		// Every other rule's value is the tuple of the body's one element, as a sequence's is, so that
		// the suite also holds the shaping of a value to the cost of the call.
		r.Value = func(p *Parser, v *valueimpl.Node, start int) *valueimpl.Node { return v }
		if i%2 == 1 {
			r.Value = func(p *Parser, v *valueimpl.Node, start int) *valueimpl.Node {
				return ShapeTuple(p, program.Shaper{K: 1}, v, start)
			}
		}
		index := int64(i)
		r.Body = func(p *Parser, min int) (*valueimpl.Node, bool) { return eval(index, p, min) }
	}
}

// evaluate runs the next evaluation of the script of the rule with the index on the engine.
func (m *ruleMachine) evaluate(index int64, p *Parser, level int) (*valueimpl.Node, bool) {
	var e ref.Eval
	if s := m.spec(index); len(s.Body) > 0 {
		e = s.Body[min(m.evals[index], int64(len(s.Body)-1))]
	}
	m.evals[index]++
	start := p.Pos
	m.log = append(m.log, fmt.Sprintf("body %s level=%d pos=%d", ref.RuleName(index), level, start))
	if e.Charge > 0 {
		m.engineMachine.Call(ruleOps.Op("budget.charge"), []any{e.Charge})
	}
	for _, id := range e.Errs {
		m.engineMachine.Call(ruleOps.Op("rec.push"), []any{m.Err(id)})
	}
	if p.Missing != nil && len(e.Missing) > 0 {
		// The grammar's code of a missing-token literal: what it charges is not the body's script's.
		c := p.Control
		p.Control = nil
		for _, t := range e.Missing {
			err := m.Err(t.Err).(*value.SyntaxError)
			if p.InsertMissing(MissingTokenEvent{Site: MissingTokenSite{int(t.Site), start, int(t.Pos)}, Err: err}) {
				p.PushRecovered(err)
			}
		}
		p.Control = c
	}
	if e.Touch > 0 {
		p.confDocTouch(start + int(e.Touch))
	}
	for _, k := range e.Captures {
		p.Frame.Vals[k] = nodes.Ptr(nodes.Data{})
	}
	p.Pos = start + int(e.Len)
	if e.Reach {
		p.ThrReach(1)
	}
	if !e.OK {
		return nil, false
	}
	return nodes.Ptr(valueimpl.NewData(valueimpl.SeqKind, 0, 0, valueimpl.FlagFresh)), true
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
	switch component {
	case exec.Rules:
		return append([]string{}, m.log...)
	case exec.Rec:
		return (&missingMachine{m.engineMachine}).Observe("recovered")
	}
	return nil
}

func (m *ruleMachine) Call(o *code.Op, args []any) (res []any) {
	defer interrupt()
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
		p.Enter()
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

// ruleEngineOps are the operations of the rules that the engine provides, with the doc operations.
var ruleEngineOps = append([]string{"rule.memo", "rule.leader", "rule.plain", "rule.docOnlyMemo",
	"rule.positional", "rule.id", "rule.seen", "rule.invoke", "rule.invokePlain", "seen.defers", "depth.enter", "depth.exit", "depth.current",
	"rec.mark", "rec.truncate", "missing.active", "missing.mark",
	"rule.threshold", "rule.lexical", "rule.reaches", "thr.enter", "thr.reach", "thr.long", "thr.far", "thr.marked", "thr.mark"}, conform.DocCoreOps...)

// ruleSuites are the suites of the engine's operations of the rules: its Document parse takes the call
// protocol, and its doc.enter starts the range of a call as the empty range at its position. The
// controlled suite checks the charges against the cost bounds and the interruptions of the budget. The
// budget-controls reference build has no budget, so it runs only the first.
func ruleSuites() []conform.Suite {
	// The call protocol counts the unit of a call before it invokes the body (units.count in call).
	s := conform.Suite{Name: "engine rules", Ops: ruleEngineOps, DocCallMemo: true, CallUnitBefore: true,
		New: func(c ref.Config) conform.Impl { return newRuleMachine(c, false) }}
	controlled := s
	controlled.Name = "engine rules, controlled"
	controlled.Free = ruleFree
	controlled.Ops = append(slices.Clone(ruleEngineOps), engineBudgetOps...)
	controlled.New = func(c ref.Config) conform.Impl { return newRuleMachine(c, true) }
	if !BudgetControlsEnabled {
		return []conform.Suite{s}
	}
	return []conform.Suite{s, controlled}
}

// ruleConformanceFailures runs the handwritten cases of the rules and seeds randomized cases of n calls
// on s, and returns the failures and the number of cases that ran.
func ruleConformanceFailures(s conform.Suite, seeds, n int) (fails []error, ran int) {
	run := func(c conform.Case) {
		skipped, err := conform.Run(s, c)
		if !skipped {
			ran++
		}
		if err != nil {
			fails = append(fails, err)
		}
	}
	for _, c := range conform.RuleCases() {
		run(c)
	}
	for seed := range seeds {
		rng := rand.New(rand.NewPCG(uint64(seed), 67))
		run(conform.RandomRule(fmt.Sprint("random_", seed), rng, s.Ops, n, seed%3 == 2))
	}
	return fails, ran
}

// TestEngineRuleCasesRun checks that every handwritten case of the rules runs on the controlled engine:
// those of the missing-token mode and of the budget too, but those that read rule.docMemo or call
// rule.run, which the engine does not have.
func TestEngineRuleCasesRun(t *testing.T) {
	if !BudgetControlsEnabled {
		t.Skip("the budget-controls reference build has no controlled engine")
	}
	s := ruleSuites()[1]
	for _, c := range conform.RuleCases() {
		if strings.HasPrefix(c.Func.Name, "rule_flags_document_") || strings.HasPrefix(c.Func.Name, "rule_run") {
			continue
		}
		if skipped, err := conform.Run(s, c); skipped || err != nil {
			t.Errorf("%s: skipped %v, %v", c.Func.Name, skipped, err)
		}
	}
}

func TestEngineRuleConformance(t *testing.T) {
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

// TestEngineRuleConformanceDetectsBrokenEngine is the negative control: the engine with one operation of
// the rules broken, as a wrong line of its printed code would break it, fails the suite.
func TestEngineRuleConformanceDetectsBrokenEngine(t *testing.T) {
	variants := map[string]func(m *ruleMachine, args []any) []any{
		"rule.memo ignores the Document": func(m *ruleMachine, args []any) []any {
			r := args[0].(*Rule)
			return []any{r.Memo && !r.Transient}
		},
		"rule.plain is true": func(m *ruleMachine, args []any) []any { return []any{true} },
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
			return []any{m.p.MemoAll && r.Memo && r.Transient}
		},
		"rule.id is the position of the rule after it": func(m *ruleMachine, args []any) []any {
			return []any{int64(args[0].(*Rule).ID + 1)}
		},
		"rule.seen is the rule's identifier": func(m *ruleMachine, args []any) []any {
			return []any{int64(args[0].(*Rule).ID)}
		},
		"seen.defers ignores the Document": func(m *ruleMachine, args []any) []any { return []any{true} },
		"rule.invoke runs the body without its own frame": func(m *ruleMachine, args []any) []any {
			p := m.p
			p.Pos = int(m.regs[exec.Pos].(int64))
			v, ok := p.InvokePlain(args[0].(*Rule), int(args[1].(int64)))
			m.regs[exec.Pos] = int64(p.Pos)
			return []any{v, ok}
		},
		"rule.memo memoizes in the missing-token mode": func(m *ruleMachine, args []any) []any {
			r := args[0].(*Rule)
			return []any{r.Memo && (!r.Transient || m.p.MemoAll)}
		},
		"rule.docOnlyMemo counts the rules that insert tokens": func(m *ruleMachine, args []any) []any {
			r := args[0].(*Rule)
			return []any{m.p.MemoAll && r.Memo && r.Transient && !r.Leader}
		},
		"rule.invokePlain leaves the tokens of a failure": func(m *ruleMachine, args []any) []any {
			p := m.p
			start, rec := int(m.regs[exec.Pos].(int64)), len(p.Recovered)
			p.Pos = start
			v, ok := p.invoke(args[0].(*Rule), int(args[1].(int64)))
			if !ok {
				p.Pos, p.Recovered = start, p.Recovered[:rec]
			}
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
				t.Fatal("no case detected the broken engine")
			}
		})
	}
}

// ruleFree are the operations of the rules that count no compute unit: a rule's policy counts are no
// event. rule.invoke and rule.invokePlain count the events of the body they evaluate, which the
// model does not state, so their charges stay within the bounds only.
var ruleFree = []string{"rule.seen", "seen.defers"}

// TestEngineRuleChargesArePinned is the negative control of the charges: the engine whose rule.invoke
// charges one more unit for each field it attaches, or whose rule.seen or seen.defers counts a unit,
// fails the controlled suite. One more unit in rule.invokePlain stays within the bound of its body.
func TestEngineRuleChargesArePinned(t *testing.T) {
	if !BudgetControlsEnabled {
		t.Skip("the variants break a charge, and the reference build charges nothing")
	}
	invoke := func(m *ruleMachine, args []any, f func(r *Rule, min int) (*valueimpl.Node, bool)) (*valueimpl.Node, bool) {
		p := m.p
		p.Pos = int(m.regs[exec.Pos].(int64))
		defer func() { m.regs[exec.Pos] = int64(p.Pos) }()
		return f(args[0].(*Rule), int(args[1].(int64)))
	}
	variants := map[string]func(m *ruleMachine, args []any) []any{
		"rule.invoke charges one more for each field it attaches": func(m *ruleMachine, args []any) []any {
			v, ok := invoke(m, args, m.p.confRuleInvoke)
			if ok && v != nil {
				for range nodes.D(v).AppendFields(nil) {
					m.p.Spend()
				}
			}
			return []any{v, ok}
		},
		// The tokens of a failure go without a charge: invoke, which leaves them, and an uncharged reset.
		"rule.invokePlain charges nothing for the tokens it removes": func(m *ruleMachine, args []any) []any {
			p := m.p
			mark, rec := p.missingMark(), len(p.Recovered)
			start := int(m.regs[exec.Pos].(int64))
			v, ok := invoke(m, args, p.invoke)
			if !ok {
				p.Pos, p.Recovered = start, p.Recovered[:rec]
				m.regs[exec.Pos] = int64(start)
				c := p.Control
				p.Control = nil
				p.ResetMissing(mark)
				p.Control = c
			}
			return []any{v, ok}
		},
		"rule.invokePlain charges one more": func(m *ruleMachine, args []any) []any {
			v, ok := invoke(m, args, m.p.confRuleInvokePlain)
			m.p.Spend()
			return []any{v, ok}
		},
		"rule.seen charges a unit": func(m *ruleMachine, args []any) []any {
			m.p.Spend()
			return []any{int64(m.p.confRuleSeen(args[0].(*Rule)))}
		},
		"seen.defers charges a unit": func(m *ruleMachine, args []any) []any {
			m.p.Spend()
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
			fails, _ := ruleConformanceFailures(s, 100, 60)
			// The operations count nothing, so a variant that charges nothing is the engine itself.
			// rule.invokePlain counts the events of its body, which the model bounds but does not
			// state, so one more unit stays within its bound and goes undetected.
			undetected := strings.Contains(name, "charges nothing") || name == "rule.invokePlain charges one more"
			if undetected != (len(fails) == 0) {
				t.Fatalf("variant undetected by design %v, failures %d", undetected, len(fails))
			}
		})
	}
}

type meteredBrokenRule struct{ brokenRule }

func (m meteredBrokenRule) Used() uint64 { return m.p.Control.Used }

// brokenRule is the engine with one operation of the rules replaced.
type brokenRule struct {
	*ruleMachine
	op   string
	call func(m *ruleMachine, args []any) []any
}

func (b brokenRule) Call(o *code.Op, args []any) (res []any) {
	if o.Name == b.op {
		defer interrupt()
		return b.call(b.ruleMachine, args)
	}
	return b.ruleMachine.Call(o, args)
}
