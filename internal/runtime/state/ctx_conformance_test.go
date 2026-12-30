package state

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The engine's dependency memo of left recursion under conformance: every ctx operation runs through
// its binding in ctx_bind_exec_test.go, which the engine's printer prints from the operation, so that
// the suite runs the code that the engine's compositions run. The conformance operations that install
// growths and lookaheads set the growths in progress directly and call LookBegin and LookEnd.

// ctxMachine binds the ctx operations of the engine, and the rest through expMachine.
type ctxMachine struct {
	*expMachine
	ctxRules []*Rule
	regs     map[string]any
	binder   conform.Binder
}

// ctxBox is the handle of a context state, which the engine holds by value.
type ctxBox struct{ c CtxState }

// growBox is the handle of a growth, which the engine holds by value.
type growBox struct{ g GrowState }

type meteredCtx struct{ *ctxMachine }

func (m meteredCtx) Used() uint64 { return m.p.Control.Used }

func newCtxMachine(cfg ref.Config, controlled bool) conform.Impl {
	var em *expMachine
	switch x := newExpMachine(cfg, controlled).(type) {
	case *expMachine:
		em = x
	case meteredExp:
		em = x.expMachine
	}
	m := &ctxMachine{expMachine: em}
	if cfg.Missing {
		m.p.StartMissing(1 << 30)
	}
	leaders := map[int64]int{}
	for i, cr := range cfg.CtxRules {
		r := &Rule{}
		r.ID, r.Cycle, r.Leader = i, int(cr.Cycle), cr.Leader
		r.Missing = i < len(cfg.MissingRules) && cfg.MissingRules[i]
		if cr.Leader && cr.Cycle != 0 {
			// The growths have their bits from their numbers (growRec.growthBit), so that the model,
			// whose growths from ref.CtxGrowthBits on have none, checks that width too.
			r.LeaderIndex = leaders[cr.Cycle]
			leaders[cr.Cycle]++
		}
		m.ctxRules = append(m.ctxRules, r)
	}
	for _, r := range m.ctxRules {
		if r.Leader && r.Cycle != 0 {
			r.CycleLeaders = leaders[int64(r.Cycle)]
		}
	}
	methods := confCtxBindings(m.p)
	methods["grow.end"] = m.growEnd
	m.binder = conform.Binder{Methods: methods, Conv: ctxConv{m}}
	if controlled {
		return meteredCtx{m}
	}
	return m
}

// growEnd runs grow.end. The printed engine call names the rule of the enclosing composition, which the
// operation does not take, so the suite finds the rule of the growth.
func (m *ctxMachine) growEnd(g GrowState) (*CtxResult, GrowState) {
	r := m.ctxRules[m.p.gamma[g.gi].key.Rule]
	return m.p.growEnd(r, &g), g
}

func (m *ctxMachine) Rule(index int64) any { return m.ctxRules[index] }

// UseRegisters hands the machine the registers of the run: the ctx operations read the position and
// the depth of lookaheads.
func (m *ctxMachine) UseRegisters(regs map[string]any) { m.regs = regs }

func (m *ctxMachine) Handle(name string) any {
	if name == conform.OprNodeOp {
		return new(valueimpl.Node)
	}
	panic("engine binding: no handle " + name)
}

func (m *ctxMachine) Call(o *code.Op, args []any) []any {
	p := m.p
	if pos, ok := m.regs[exec.Pos].(int64); ok {
		p.Pos = int(pos)
	}
	if silent, ok := m.regs[exec.Silent].(int64); ok {
		p.Silent = int(silent)
	}
	if strings.HasPrefix(o.Name, "test.") && o.Name != conform.OprNodeOp && (slices.Contains(conform.CtxTestOps, o.Name) || slices.Contains(conform.CtxMissingOps, o.Name)) {
		// The conformance operations charge nothing.
		control := p.Control
		p.Control = nil
		defer func() { p.Control = control }()
		m.testOp(o.Name, args)
		return nil
	}
	if !strings.HasPrefix(o.Name, "ctx.") && !strings.HasPrefix(o.Name, "grow.") && o.Name != "memo.setPresent" {
		return m.expMachine.Call(o, args)
	}
	defer interrupt()
	if o.Name == "memo.setPresent" {
		d, c := args[0].(*memoDraft[*valueimpl.Node]), args[1].(*ctxBox)
		*d, c.c = p.confMemoSetPresent(*d, c.c)
		return nil
	}
	res := m.binder.Call(o, args)
	k := len(o.Results)
	for i, prm := range o.Params {
		switch prm.Type {
		case code.THandle(exec.Ctx):
			args[i].(*ctxBox).c = res[k].(*ctxBox).c
			k++
		case code.THandle(exec.Grow):
			args[i].(*growBox).g = res[k].(*growBox).g
			k++
		}
	}
	if slices.Contains(o.Writes, exec.Pos) {
		// The run compares the position that the operation wrote with the model's.
		m.regs[exec.Pos] = int64(p.Pos)
	}
	return res[:len(o.Results)]
}

// testOp runs a conformance operation of the growths.
func (m *ctxMachine) testOp(name string, args []any) {
	p := m.p
	seed := func(ok bool, end int64) *CtxResult {
		return &CtxResult{Ok: ok, End: int32(end), Examined: uint32(end), From: int32(p.Pos)}
	}
	switch name {
	case ref.CtxGrowOp:
		r := args[0].(*Rule)
		p.gamma = append(p.gamma, growRec{key: p.GrowKey(r, int(args[1].(int64))),
			seed: seed(args[2].(bool), args[3].(int64)), id: uint64(args[4].(int64)), num: growthNumber(r, int(args[1].(int64))), cycle: int32(r.Cycle)})
	case ref.CtxReseedOp:
		g := &p.gamma[len(p.gamma)-1]
		pos := p.Pos
		p.Pos = g.key.Pos
		g.seed, g.id = seed(args[0].(bool), args[1].(int64)), uint64(args[2].(int64))
		p.Pos = pos
	case ref.CtxUngrowOp:
		p.dropTable(len(p.gamma) - 1)
		p.gamma = p.gamma[:len(p.gamma)-1]
		if len(p.gamma) == 0 {
			clear(p.interned) // as GrowEnd does
			p.internSeq = 0
		}
	case ref.CtxInsertedOp:
		e := p.gamma[len(p.gamma)-1].seed
		if p.Missing.Seeds == nil {
			p.Missing.Seeds = map[*CtxResult][]MissingTokenEvent{}
		}
		p.Missing.Seeds[e] = append(p.Missing.Seeds[e], MissingTokenEvent{})
	case ref.CtxLookBeginOp:
		p.LookBegin(int(args[0].(int64)))
	case ref.CtxLookEndOp:
		p.LookEnd(args[0].(bool))
	}
}

// ctxConv converts the handles of the ctx operations of the engine.
type ctxConv struct{ m *ctxMachine }

func (c ctxConv) ToImpl(arg any, t reflect.Type) (reflect.Value, bool) {
	switch a := arg.(type) {
	case *ctxBox:
		return reflect.ValueOf(a.c), true
	case *growBox:
		return reflect.ValueOf(a.g), true
	case *errorList:
		return reflect.ValueOf(a.e), true
	case *memoBox[*valueimpl.Node]:
		return reflect.ValueOf(a.e), true
	case keptID:
		return reflect.ValueOf(c.m.kept[a]), true
	case int64:
		if t == reflect.TypeFor[KeyVals]() {
			return reflect.ValueOf(KeyVals{Env: c.m.vals[a]}), true
		}
	}
	return reflect.Value{}, false
}

func (c ctxConv) FromImpl(v reflect.Value) (any, bool) {
	switch x := v.Interface().(type) {
	case CtxState:
		return &ctxBox{x}, true
	case GrowState:
		return &growBox{x}, true
	case *CtxResult:
		if x == nil {
			return nil, true
		}
	case []ExpID:
		return c.m.keptHandle(x), true
	case RecEntry:
		// A list of no errors has no identity of its own, as the model's null handle.
		if x.None() {
			return nil, true
		}
		return c.m.handle(x), true
	}
	return nil, false
}

// ctxFree are the operations of the growth that count no compute unit: the composition counts each
// step that evaluates the body (spec/runtime/parsing.md#compute-units), and a step taken from the table
// of a context counts none.
var ctxFree = []string{"grow.begin", "grow.adopt", "grow.memoStep", "grow.isolate", "grow.keepStep", "grow.grew",
	"grow.adoptStep", "grow.end"}

// ctxSuites are the suites of the engine's dependency memo, with and without charge controls.
func ctxSuites() []conform.Suite {
	var suites []conform.Suite
	for _, controlled := range []bool{false, true} {
		names := conform.CtxSuiteOps()
		if controlled {
			names = append(names, engineBudgetOps...)
		}
		suites = append(suites, conform.Suite{
			Name: fmt.Sprintf("engine ctx (controlled=%v)", controlled),
			Ops:  names,
			New:  func(c ref.Config) conform.Impl { return newCtxMachine(c, controlled) },
			// The growth counts nothing in every build, the reference build included, so its operations are
			// free there too.
			Free: ctxFree,
		})
	}
	return suites
}

// withTuning returns s with the settings t on the parser of every machine that s creates.
func withTuning(s conform.Suite, t Tuning) conform.Suite {
	inner := s.New
	s.New = func(c ref.Config) conform.Impl {
		im := inner(c)
		if m, ok := im.(*ctxMachine); ok {
			m.p.SetTuning(t)
		}
		return im
	}
	return s
}

// ctxConformanceFailures runs the handwritten cases of the dependency memo and seeds randomized cases
// of n calls on s, and returns the failures and the number of cases that ran.
func ctxConformanceFailures(s conform.Suite, seeds, n int) (fails []error, ran int) {
	run := func(c conform.Case) {
		skipped, err := conform.Run(s, c)
		if !skipped {
			ran++
		}
		if err != nil {
			fails = append(fails, err)
		}
	}
	for _, c := range conform.CtxCases() {
		run(c)
	}
	for seed := range seeds {
		run(conform.RandomCtx(fmt.Sprint("random_", seed), rand.New(rand.NewPCG(uint64(seed), 67)), n))
	}
	return fails, ran
}

func TestEngineCtxConformance(t *testing.T) {
	seeds := 300
	if testing.Short() {
		seeds = 30
	}
	for _, s := range ctxSuites() {
		fails, ran := ctxConformanceFailures(s, seeds, 200)
		// The controlled suite leaves out the steps of a growth in a context and grow.end (the model declares no cost for them,
		// TODO #310), so it skips the cases that use them: of the 318 cases that the uncontrolled suite runs
		// with 300 seeds, 245 run. Three quarters of the seeds is the floor, just under that count: it keeps
		// cases from being skipped by mistake; the uncontrolled suite runs them all.
		if ran < seeds*3/4 {
			t.Fatalf("%s: only %d cases ran", s.Name, ran)
		}
		for _, err := range fails[:min(len(fails), 3)] {
			t.Error(err)
		}
	}
}

// brokenCtx is the engine with one operation of the dependency memo replaced.
type brokenCtx struct {
	*ctxMachine
	op   string
	edit func(call func(op string, args ...any) []any, args []any) []any
}

func (b brokenCtx) Call(o *code.Op, args []any) []any {
	if o.Name != b.op {
		return b.ctxMachine.Call(o, args)
	}
	mod := conform.CtxModule()
	return b.edit(func(op string, a ...any) []any { return b.ctxMachine.Call(mod.Op(op), a) }, args)
}

// missingBrokenCtx is the engine whose operation op runs as outside a lookahead or, with plain, as if no
// rule could insert a token.
type missingBrokenCtx struct {
	*ctxMachine
	op    string
	plain bool
}

func (b missingBrokenCtx) Call(o *code.Op, args []any) []any {
	if o.Name != b.op {
		return b.ctxMachine.Call(o, args)
	}
	if b.plain {
		for _, r := range b.ctxRules {
			defer func(missing bool) { r.Missing = missing }(r.Missing)
			r.Missing = false
		}
	} else if silent, ok := b.regs[exec.Silent]; ok {
		defer func() { b.regs[exec.Silent] = silent }()
		b.regs[exec.Silent] = int64(0)
	}
	return b.ctxMachine.Call(o, args)
}

// TestEngineCtxConformanceDetectsBrokenMissing is the negative control of the cases in the missing-token
// mode: the engine that treats a rule that can insert as another rule, or a lookahead as no lookahead,
// where a call or a growth begins, fails one of them.
func TestEngineCtxConformanceDetectsBrokenMissing(t *testing.T) {
	for _, br := range []struct {
		name, op string
		plain    bool
	}{
		{"a lookahead reads a seed that holds a token", "ctx.enter", false},
		{"a context keeps a result of a rule that can insert", "ctx.enter", true},
		{"a growth in a lookahead is the one outside", "grow.begin", false},
		{"a growth of a rule that can insert memoizes its steps", "grow.begin", true},
	} {
		t.Run(br.name, func(t *testing.T) {
			s := ctxSuites()[0]
			s.New = func(c ref.Config) conform.Impl {
				return missingBrokenCtx{newCtxMachine(c, false).(*ctxMachine), br.op, br.plain}
			}
			for _, c := range conform.CtxCases() {
				if !c.Config.Missing {
					continue
				}
				if _, err := conform.Run(s, c); err != nil {
					return
				}
			}
			t.Fatal("no case detected the broken engine")
		})
	}
}

// TestEngineCtxConformanceDetectsBrokenEngine is the negative control: the engine with one operation
// of the dependency memo broken, as a wrong line of its printed code would break it, or with one of
// the checks of its reuse broken (Tuning.MemoMut), fails the suite. The mutations of how a reuse
// replays the dependencies of observations need reseeded lookaheads under nested reuses, which the
// cases do not reach; the differential tests on cycle grammars detect them.
func TestEngineCtxConformanceDetectsBrokenEngine(t *testing.T) {
	for _, br := range conform.CtxBrokenOps() {
		t.Run(br.Name, func(t *testing.T) {
			s := ctxSuites()[0]
			s.New = func(c ref.Config) conform.Impl {
				return brokenCtx{newCtxMachine(c, false).(*ctxMachine), br.Op, br.Edit}
			}
			if fails, _ := ctxConformanceFailures(s, 60, 250); len(fails) == 0 {
				t.Fatal("no case detected the broken engine")
			}
		})
	}
	for _, mu := range []struct {
		name string
		kind int
	}{{"ignore seeds", CtxIgnoreSeeds}, {"ignore observations", CtxIgnoreObs}, {"ignore present sets", CtxIgnorePresent},
		{"one identity for wide present sets", CtxConstWide}, {"narrow present sets", CtxNarrowPresent},
		{"a lookup replays no dependencies", CtxNoReplayLookup},
		{"equal steps share an identity without being compared", CtxNoCanonical},
		{"a growth takes no memoized step", CtxNoStepMemo},
		{"the keep of a leader's result changes the result", CtxKeepInPlace},
		{"a jump passes on no dependencies", CtxNoJumpReplayDeps},
		{"a jump passes on no expectations", CtxNoJumpMergeExp},
		{"a memoized step passes on no dependencies", CtxNoStepReplayDeps},
		{"a memoized step passes on no expectations", CtxNoStepMergeExp}} {
		t.Run(mu.name, func(t *testing.T) {
			s := withTuning(ctxSuites()[0], Tuning{MemoMut: mu.kind})
			if fails, _ := ctxConformanceFailures(s, 60, 250); len(fails) == 0 {
				t.Fatal("no case detected the broken engine")
			}
		})
	}
}

// chargedCtx is the engine with charge controls whose operation op charges one unit less or more than
// it does.
type chargedCtx struct {
	meteredCtx
	op   string
	more bool
}

func (c chargedCtx) Call(o *code.Op, args []any) []any {
	if o.Name != c.op {
		return c.meteredCtx.Call(o, args)
	}
	p := c.p
	if c.more {
		defer p.Spend()
	} else {
		control := p.Control
		p.Control = nil
		defer func() { p.Control = control }()
	}
	return c.meteredCtx.Call(o, args)
}

// TestEngineCtxConformanceDetectsCharges is the negative control of the charges of the growth: the engine with
// an operation of ctxFree charging a unit fails the controlled suite, and the one that charges none while
// they run passes it.
func TestEngineCtxConformanceDetectsCharges(t *testing.T) {
	if !BudgetControlsEnabled {
		t.Skip("the mutants change charges, and the reference build charges nothing")
	}
	for _, op := range ctxFree {
		for _, more := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s more=%v", op, more), func(t *testing.T) {
				s := ctxSuites()[1]
				s.New = func(c ref.Config) conform.Impl {
					return chargedCtx{newCtxMachine(c, true).(meteredCtx), op, more}
				}
				// The operations count nothing, so the variant that charges nothing is the engine itself.
				if fails, _ := ctxConformanceFailures(s, 60, 250); more == (len(fails) == 0) {
					t.Fatalf("more=%v: %d failures", more, len(fails))
				}
			})
		}
	}
}
