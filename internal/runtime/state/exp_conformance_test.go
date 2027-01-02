package state

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The engine's expectation record under conformance: every operation of the record runs through its
// binding in exp_bind_exec_test.go, which the engine's printer prints from the operation, so that the
// suite runs the code that the engine's compositions run.

// expMachine binds the expectation record of the engine, and the memo through engineMachine.
type expMachine struct {
	*engineMachine
	metered bool
	// kept are the kept sets by identity: the start of their memory and their length.
	kept map[keptID][]ExpID
	// setWith is the kept set that memo.setExpected gave each draft last. The entry of a draft keeps a set of one
	// expectation in place (memoExt.exp), so the set it returns is that set by its contents, not by
	// its memory.
	setWith map[*memoDraft[*valueimpl.Node]]keptID
}

// keptID is the identity of a kept set of the engine, a slice: equal identities are one set.
type keptID struct {
	data *ExpID
	n    int
}

// markHandle and setHandle are new handles for each isolation and each set it returns, which have no
// identity of their own in the engine.
type markHandle struct{ m ExpMark }

type setHandle struct{ s []ExpID }

type meteredExp struct{ *expMachine }

func (m meteredExp) Used() uint64 { return m.p.Control.Used }

func newExpMachine(cfg ref.Config, controlled bool) conform.Impl {
	var em *engineMachine
	switch x := newEngineMachine(cfg, controlled, false).(type) {
	case *engineMachine:
		em = x
	case meteredEngine:
		em = x.engineMachine
	}
	em.p.Expectations = !cfg.NoExpectations
	m := &expMachine{engineMachine: em, metered: controlled, kept: map[keptID][]ExpID{}, setWith: map[*memoDraft[*valueimpl.Node]]keptID{}}
	if controlled {
		return meteredExp{m}
	}
	return m
}

func (m *expMachine) Exp(id int64) any { return ExpID(id) }

func (m *expMachine) Placeholder() any { return ExpFar }

// keptHandle returns the handle of the kept set k.
func (m *expMachine) keptHandle(k []ExpID) keptID {
	id := keptID{unsafe.SliceData(k), len(k)}
	if id.n == 0 {
		id.data = nil
	}
	m.kept[id] = k
	return id
}

func (m *expMachine) Call(o *code.Op, args []any) (res []any) {
	defer interrupt()
	p := m.p
	switch o.Name {
	case "exp.isolate":
		return []any{&markHandle{p.confExpIsolate(int(args[0].(int64)))}}
	case "exp.unisolate":
		far, s := p.confExpUnisolate(args[0].(*markHandle).m)
		return []any{int64(far), &setHandle{s}}
	case "exp.isolateFrom":
		return []any{&markHandle{p.confExpIsolateFrom(int(args[0].(int64)))}}
	case "exp.unisolateFrom":
		far, s := p.confExpUnisolateFrom(args[0].(*markHandle).m)
		return []any{int64(far), &setHandle{s}}
	case "exp.farthest":
		return []any{int64(p.confExpFarthest())}
	case "exp.recording":
		return []any{p.confExpRecording()}
	case "exp.reset":
		p.confExpReset(int(args[0].(int64)))
		return nil
	case "exp.advance":
		p.confExpAdvance(int(args[0].(int64)))
		return nil
	case "exp.advances":
		return []any{p.confExpAdvances()}
	case "exp.fresh":
		return []any{p.confExpFresh()}
	case "exp.placeholder":
		p.confExpPlaceholder()
		return nil
	case "exp.maybe":
		return []any{p.confExpMaybe(args[0].(ExpID))}
	case "exp.count":
		return []any{int64(p.confExpCount())}
	case "exp.at":
		return []any{p.confExpAt(int(args[0].(int64)))}
	case "exp.add":
		p.confExpAdd(args[0].(ExpID))
		return nil
	case "exp.setCount":
		return []any{int64(p.confExpSetCount(args[0].(*setHandle).s))}
	case "exp.setAt":
		return []any{p.confExpSetAt(args[0].(*setHandle).s, int(args[1].(int64)))}
	case "exp.keptCount":
		return []any{int64(p.confExpKeptCount(m.kept[args[0].(keptID)]))}
	case "exp.keptAt":
		return []any{p.confExpKeptAt(m.kept[args[0].(keptID)], int(args[1].(int64)))}
	case "exp.empty":
		return []any{m.keptHandle(p.confExpEmpty())}
	case "exp.last":
		return []any{m.keptHandle(p.confExpLast())}
	case "exp.copy":
		return []any{m.keptHandle(p.confExpCopy(args[0].(*setHandle).s))}
	case "memo.far":
		return []any{int64(p.confMemoFar(args[0].(*memoBox[*valueimpl.Node]).e))}
	case "memo.expected":
		e := args[0].(*memoBox[*valueimpl.Node])
		s := p.confMemoExpected(e.e)
		if id, ok := m.setWith[e.from]; ok && len(s) == 1 && slices.Equal(s, m.kept[id]) {
			return []any{id}
		}
		return []any{m.keptHandle(s)}
	case "memo.setExpected":
		d := args[0].(*memoDraft[*valueimpl.Node])
		*d = p.confMemoSetExpected(*d, int(args[1].(int64)), m.kept[args[2].(keptID)])
		m.setWith[d] = args[2].(keptID)
		return nil
	}
	return m.engineMachine.Call(o, args)
}

// expSuites are the suites of the engine's expectation record: with and without charge controls, and
// with the Document memo, whose edits move the expectations of an entry.
func expSuites() []conform.Suite {
	var suites []conform.Suite
	for _, controlled := range []bool{false, true} {
		ops := slices.Clone(conform.ExpOps)
		if controlled {
			ops = append(ops, engineBudgetOps...)
		}
		suites = append(suites, conform.Suite{
			Name:      fmt.Sprintf("engine expectations (controlled=%v)", controlled),
			Ops:       ops,
			LazyEdits: true,
			New:       func(c ref.Config) conform.Impl { return newExpMachine(c, controlled) },
		})
	}
	return suites
}

// expConformanceFailures runs the handwritten cases of the expectation record and seeds randomized
// cases of n calls on s, and returns the failures and the number of cases that ran.
func expConformanceFailures(s conform.Suite, seeds, n int) (fails []error, ran int) {
	run := func(c conform.Case) {
		skipped, err := conform.Run(s, c)
		if !skipped {
			ran++
		}
		if err != nil {
			fails = append(fails, err)
		}
	}
	for _, c := range conform.ExpCases() {
		run(c)
	}
	for seed := range seeds {
		rng := rand.New(rand.NewPCG(uint64(seed), 66))
		run(conform.RandomExp(fmt.Sprint("random_", seed), rng, conform.RecordOps, n, ref.Config{NoExpectations: seed%3 == 2}))
	}
	return fails, ran
}

func TestEngineExpConformance(t *testing.T) {
	seeds := 300
	if testing.Short() {
		seeds = 30
	}
	for _, s := range expSuites() {
		t.Run(s.Name, func(t *testing.T) {
			fails, ran := expConformanceFailures(s, seeds, 150)
			if ran < seeds {
				t.Fatalf("only %d cases ran", ran)
			}
			for _, err := range fails {
				t.Error(err)
			}
		})
	}
}

// TestEngineExpConformanceDetectsBrokenEngine is the negative control: the engine with one operation
// of the record broken, as a wrong line of its printed code would break it, fails the suite.
func TestEngineExpConformanceDetectsBrokenEngine(t *testing.T) {
	variants := map[string]func(m *expMachine, args []any) []any{
		"exp.reset keeps the entries": func(m *expMachine, args []any) []any {
			m.p.Farthest = int(args[0].(int64))
			return nil
		},
		// maybe then answers false for an entry of the record.
		"exp.add leaves the filter": func(m *expMachine, args []any) []any {
			m.p.Exp = append(m.p.Exp, args[0].(ExpID))
			return nil
		},
		"exp.unisolate returns the restored record": func(m *expMachine, args []any) []any {
			mk := args[0].(*markHandle).m
			far, _ := m.p.Unisolate(mk)
			return []any{int64(far), &setHandle{m.p.Exp[mk.Base:]}}
		},
		// The kept set is the set itself, which the record overwrites.
		"exp.copy aliases the record": func(m *expMachine, args []any) []any {
			s := args[0].(*setHandle).s
			m.p.LastKept = s
			return []any{m.keptHandle(s)}
		},
		"exp.isolate keeps the farthest position": func(m *expMachine, args []any) []any {
			return []any{&markHandle{m.p.Isolate(m.p.Farthest)}}
		},
		// The shortcut of the threshold call taken where the record is at the position or later.
		"exp.isolateFrom shares every record": func(m *expMachine, args []any) []any {
			return []any{&markHandle{ExpMark{Far: int(args[0].(int64)), Base: -1}}}
		},
		"exp.isolateFrom sets every record aside": func(m *expMachine, args []any) []any {
			return []any{&markHandle{m.p.Isolate(int(args[0].(int64)))}}
		},
		"exp.unisolateFrom returns a shared record from before the position": func(m *expMachine, args []any) []any {
			mk := args[0].(*markHandle).m
			if mk.Base >= 0 {
				far, s := m.p.Unisolate(mk)
				return []any{int64(far), &setHandle{s}}
			}
			return []any{int64(max(m.p.Farthest, mk.Far)), &setHandle{m.p.Exp[m.p.ExpBase:]}}
		},
		"memo.far reads the end of the entry": func(m *expMachine, args []any) []any {
			return []any{int64(args[0].(*memoBox[*valueimpl.Node]).e.end())}
		},
		"memo.expected returns the set kept last": func(m *expMachine, args []any) []any {
			return []any{m.keptHandle(m.p.LastKept)}
		},
		"memo.setExpected keeps the far position": func(m *expMachine, args []any) []any {
			args[0].(*memoDraft[*valueimpl.Node]).exps = m.kept[args[2].(keptID)]
			return nil
		},
	}
	for name, v := range variants {
		t.Run(name, func(t *testing.T) {
			if name == "exp.add leaves the filter" && !ExpectationFilter {
				t.Skip("the reference build (sxir_reference_expectation_filter) never consults the filter, so an entry left out of it changes nothing")
			}
			op := strings.Fields(name)[0]
			s := conform.Suite{Name: name, Ops: conform.ExpOps, LazyEdits: true, New: func(c ref.Config) conform.Impl {
				return brokenExp{newExpMachine(c, false).(*expMachine), op, v}
			}}
			if fails, _ := expConformanceFailures(s, 100, 150); len(fails) == 0 {
				t.Fatal("no case detected the broken engine")
			}
		})
	}
}

// brokenExp is the engine with one operation of the record replaced.
type brokenExp struct {
	*expMachine
	op   string
	call func(m *expMachine, args []any) []any
}

func (b brokenExp) Call(o *code.Op, args []any) []any {
	if o.Name == b.op {
		return b.call(b.expMachine, args)
	}
	return b.expMachine.Call(o, args)
}

// brokenExpCharge is the metered engine whose op charges one unit beyond its work.
type brokenExpCharge struct {
	meteredExp
	op string
}

func (b brokenExpCharge) Call(o *code.Op, args []any) []any {
	res := b.meteredExp.Call(o, args)
	if o.Name == b.op {
		b.p.Control.Charge(1)
	}
	return res
}

// TestEngineExpConformanceDetectsCharges is the negative control of the charges: the metered engine whose
// operation of the memo's expectations charges a unit, which its cost bound does not allow, fails the
// suite.
func TestEngineExpConformanceDetectsCharges(t *testing.T) {
	if !BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	for _, op := range []string{"memo.far", "memo.expected", "memo.setExpected"} {
		t.Run(op+" charges a unit", func(t *testing.T) {
			s := expSuites()[1]
			s.New = func(c ref.Config) conform.Impl {
				return brokenExpCharge{newExpMachine(c, true).(meteredExp), op}
			}
			fails, _ := expConformanceFailures(s, 10, 150)
			if len(fails) == 0 {
				t.Fatal("no case detected the charge")
			}
			if msg := fails[0].Error(); !strings.Contains(msg, "more than the bound") {
				t.Fatalf("the first failure is not the charge: %s", msg)
			}
		})
	}
}
