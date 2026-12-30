package libgo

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

// The dependency memo of left recursion of the node library under conformance: every ctx operation runs
// through its binding in ctx_bind_exec_test.go, which the test that copies the library prints with the
// library's printer, so that the suite runs the code that the library's compositions run. The
// conformance operations that install growths and lookaheads set the growths in progress directly
// and call LookBegin and LookEnd.

// ctxMachine binds the ctx operations of the library, and the rest through expMachine.
type ctxMachine struct {
	*expMachine
	ctxRules []*Rule
	regs     map[string]any
	binder   conform.Binder
}

// ctxBox is the handle of a context state, which the library holds by value.
type ctxBox struct{ c ctxCallState }

// growBox is the handle of a growth, which the library holds by value.
type growBox struct{ g growState }

type meteredCtx struct{ *ctxMachine }

func (m meteredCtx) Used() uint64 { return m.p.Units }

func newCtxMachine(cfg ref.Config, controlled bool) conform.Impl {
	var em *expMachine
	switch x := newExpMachine(cfg, controlled).(type) {
	case *expMachine:
		em = x
	case meteredExp:
		em = x.expMachine
	}
	m := &ctxMachine{expMachine: em}
	// The library keeps the seed of a growth outside a context in the record of the growth, where
	// ctx.enter returns it; a parse reads it at once, but a case holds it as a handle. Room for every
	// growth of a case keeps the records, and with them those seeds, where they are.
	m.p.gamma = make([]growRec, 0, 64)
	for i, cr := range cfg.CtxRules {
		m.ctxRules = append(m.ctxRules, &Rule{Id: i, Cycle: int32(cr.Cycle), Leader: cr.Leader,
			Missing: i < len(cfg.MissingRules) && cfg.MissingRules[i]})
	}
	if cfg.Missing {
		m.p.missing = &missingState{limit: 1 << 30}
	}
	numberLeaders(m.ctxRules)
	if maxGrowthBits != ref.CtxGrowthBits {
		panic("library binding: the model gives a bit to another number of growths")
	}
	methods := confCtxBindings(m.p)
	methods["grow.end"] = m.growEnd
	m.binder = conform.Binder{Methods: methods, Conv: ctxConv{m}}
	if controlled {
		return meteredCtx{m}
	}
	return m
}

// growEnd runs grow.end, whose printed call returns the result by value: the handle of a result is its
// pointer.
func (m *ctxMachine) growEnd(g growState) (*ctxResult, growState) {
	r := m.p.growEnd(&g)
	return &r, g
}

func (m *ctxMachine) Rule(index int64) any { return m.ctxRules[index] }

// UseRegisters hands the machine the registers of the run: the ctx operations read the position and
// the depth of lookaheads.
func (m *ctxMachine) UseRegisters(regs map[string]any) { m.regs = regs }

func (m *ctxMachine) Handle(name string) any {
	if name == conform.OprNodeOp {
		return new(valueimpl.Node)
	}
	panic("library binding: no handle " + name)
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
		// The conformance operations count no unit.
		units := p.Units
		defer func() { p.Units = units }()
		m.testOp(o.Name, args)
		return nil
	}
	if !strings.HasPrefix(o.Name, "ctx.") && !strings.HasPrefix(o.Name, "grow.") && o.Name != "memo.setPresent" {
		return m.expMachine.Call(o, args)
	}
	defer interrupted()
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
	switch o.Name {
	case "ctx.pop", "ctx.storeMemo", "ctx.storeCtx":
		res[0] = map[int64]int64{storeNowhere: ref.CtxStoreNowhere, storeMemo: ref.CtxStoreMemo, storeCtx: ref.CtxStoreCtx}[res[0].(int64)]
	}
	return res[:len(o.Results)]
}

// testOp runs a conformance operation of the growths.
func (m *ctxMachine) testOp(name string, args []any) {
	p := m.p
	seed := func(ok bool, end int64) *ctxResult {
		return &ctxResult{ok: ok, end: int(end), examined: int(end)}
	}
	switch name {
	case ref.CtxGrowOp:
		r := args[0].(*Rule)
		p.gamma = append(p.gamma, growRec{rule: int32(r.Id), min: int32(args[1].(int64)), ms: p.missingSilent(r), pos: p.Pos, cycle: r.Cycle,
			num: growthNumber(r, int32(args[1].(int64))), seed: seed(args[2].(bool), args[3].(int64)), id: uint64(args[4].(int64))})
	case ref.CtxReseedOp:
		g := &p.gamma[len(p.gamma)-1]
		g.seed, g.id = seed(args[0].(bool), args[1].(int64)), uint64(args[2].(int64))
	case ref.CtxUngrowOp:
		p.dropTable(len(p.gamma) - 1)
		p.gamma = p.gamma[:len(p.gamma)-1]
		if len(p.gamma) == 0 {
			// As growEnd does.
			clear(p.interned)
			p.internSeq = 0
		}
	case ref.CtxInsertedOp:
		s := p.seedAt(len(p.gamma) - 1)
		s.ins = append(s.ins, missingToken{})
	case ref.CtxLookBeginOp:
		p.LookBegin(int(args[0].(int64)))
	case ref.CtxLookEndOp:
		p.LookEnd(args[0].(bool))
	}
}

// ctxConv converts the handles of the ctx operations of the library.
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
		if t == reflect.TypeFor[[]any]() {
			return reflect.ValueOf(c.m.vals[a]), true
		}
	}
	return reflect.Value{}, false
}

func (c ctxConv) FromImpl(v reflect.Value) (any, bool) {
	switch x := v.Interface().(type) {
	case ctxCallState:
		return &ctxBox{x}, true
	case growState:
		return &growBox{x}, true
	case []ExpID:
		return c.m.keptHandle(x), true
	case recEntry:
		// A list of no errors has no identity of its own, as the model's null handle.
		if x.None() {
			return nil, true
		}
		return c.m.lists.handle(x), true
	}
	return nil, false
}

// ctxFree are the operations of the growth that count no compute unit: the composition counts each
// step that evaluates the body (spec/runtime/parsing.md#compute-units), and a step taken from the table
// of a context counts none.
var ctxFree = []string{"grow.begin", "grow.adopt", "grow.memoStep", "grow.isolate", "grow.keepStep", "grow.grew",
	"grow.adoptStep", "grow.end"}

// ctxSuites are the suites of the library's dependency memo, with and without charge controls.
func ctxSuites() []conform.Suite {
	var suites []conform.Suite
	for _, controlled := range []bool{false, true} {
		names := conform.CtxSuiteOps()
		if controlled {
			names = append(names, rtBudgetOps...)
		}
		suites = append(suites, conform.Suite{
			Name: fmt.Sprintf("runtime ctx (controlled=%v)", controlled),
			Ops:  names,
			New:  func(c ref.Config) conform.Impl { return newCtxMachine(c, controlled) },
			Free: ctxFree,
		})
	}
	return suites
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
		run(conform.RandomCtx(fmt.Sprint("random_", seed), rand.New(rand.NewPCG(uint64(seed), 68)), n))
	}
	return fails, ran
}

func TestExecConformanceCtx(t *testing.T) {
	seeds := 300
	if testing.Short() {
		seeds = 30
	}
	for _, s := range ctxSuites() {
		fails, ran := ctxConformanceFailures(s, seeds, 200)
		// The controlled suite leaves out the operations of the growth in a context, so it skips the cases
		// that use them.
		if ran < seeds/2 {
			t.Fatalf("%s: only %d cases ran", s.Name, ran)
		}
		for _, err := range fails[:min(len(fails), 3)] {
			t.Error(err)
		}
	}
}

// brokenCtx is the library with one operation of the dependency memo replaced.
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

// TestExecConformanceCtxDetectsBrokenLib is the negative control: the library with one operation
// of the dependency memo broken, as a wrong line of its printed code would break it, fails the suite.
func TestExecConformanceCtxDetectsBrokenLib(t *testing.T) {
	for _, br := range conform.CtxBrokenOps() {
		t.Run(br.Name, func(t *testing.T) {
			s := ctxSuites()[0]
			s.New = func(c ref.Config) conform.Impl {
				return brokenCtx{newCtxMachine(c, false).(*ctxMachine), br.Op, br.Edit}
			}
			if fails, _ := ctxConformanceFailures(s, 60, 250); len(fails) == 0 {
				t.Fatal("no case detected the broken library")
			}
		})
	}
}

// missingBrokenCtx is the library whose operation op runs as outside a lookahead or, with plain, as if no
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

// TestExecConformanceCtxDetectsBrokenMissing is the negative control of the cases in the missing-token
// mode: the library that treats a rule that can insert as another rule, or a lookahead as no lookahead,
// where a call or a growth begins, fails one of them.
func TestExecConformanceCtxDetectsBrokenMissing(t *testing.T) {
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
			t.Fatal("no case detected the broken library")
		})
	}
}

// chargedCtx is the library with limit controls whose operation op counts no unit while it runs, or one
// unit more than it does.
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
		defer p.unitsSized(1)
	} else {
		on := p.units.on
		p.units.on = false
		defer func() { p.units.on = on }()
	}
	return c.meteredCtx.Call(o, args)
}

// TestExecConformanceCtxDetectsCharges is the negative control of the units of the growth: the library
// with an operation of ctxFree counting a unit fails the controlled suite, and the one that counts none
// while they run passes it.
func TestExecConformanceCtxDetectsCharges(t *testing.T) {
	for _, op := range ctxFree {
		for _, more := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s more=%v", op, more), func(t *testing.T) {
				s := ctxSuites()[1]
				s.New = func(c ref.Config) conform.Impl {
					return chargedCtx{newCtxMachine(c, true).(meteredCtx), op, more}
				}
				// The operations count nothing, so the variant that counts nothing while they run is the
				// library itself.
				if fails, _ := ctxConformanceFailures(s, 60, 250); more == (len(fails) == 0) {
					t.Fatalf("more=%v: %d failures", more, len(fails))
				}
			})
		}
	}
}
