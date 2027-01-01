package libgo

import (
	"fmt"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// memo.put of the typed library under conformance, through its printed binding (confMemoPut). The node library's
// calls do not run the operation: they store a draft by Parser.memoStore, which the other suites of the memo run.

// putMachine binds memo.put of the typed library, and the rest through texpMachine.
type putMachine struct {
	*texpMachine
	// taken counts the stores that memo.put took.
	taken *int
}

type meteredPut struct{ putMachine }

func (m meteredPut) Used() uint64 { return m.p.Units }

func newPutMachine(cfg ref.Config, controlled bool, taken *int) conform.Impl {
	switch x := newTExpMachine(cfg, controlled).(type) {
	case *texpMachine:
		return putMachine{x, taken}
	case meteredTExp:
		return meteredPut{putMachine{x.texpMachine, taken}}
	}
	panic("typed library binding: another machine")
}

// Values returns no values for the identifier 0: the key of a call without variables.
func (m putMachine) Values(id int64) any {
	if id == 0 {
		m.vals[id] = []any{}
		return id
	}
	return m.texpMachine.Values(id)
}

func (m putMachine) Handle(name string) any {
	if name == conform.OprNodeOp {
		return new(valueimpl.Node)
	}
	panic("typed library binding: no handle " + name)
}

func (m putMachine) Call(o *code.Op, args []any) []any {
	switch o.Name {
	case ref.CtxStateOp:
		return []any{&ctxBox{ctxCallState{present: uint32(args[0].(int64))}}}
	case "memo.put":
		i := func(k int) int { return int(args[k].(int64)) }
		env := m.vals[args[3].(int64)]
		took, _ := m.p.confMemoPut(i(0), i(1), i(2), env, args[4].(*ctxBox).c, args[5].(bool), i(6), args[7].(bool), args[8], i(9), m.kept[args[10].(keptID)])
		if took {
			*m.taken++
			// A draft that nothing stored stands for the one that the entry would have had.
			d := new(memoDraft[any])
			m.setWith[d] = args[10].(keptID)
			m.entries.stored(d, m.p.memoGet(i(0), i(1), i(2), env, false))
		}
		return []any{took}
	case "memo.draft":
		d := conformDraft[any](args)
		if args[4] != nil {
			d.v, d.ref = args[4], d.ref|memoValued
		}
		return []any{d}
	case "memo.value":
		return []any{args[0].(*memoBox[any]).e.value()}
	}
	return m.texpMachine.Call(o, args)
}

// putSuites are the suites of memo.put of the typed library, with and without charge controls.
func putSuites(taken *int) []conform.Suite {
	var suites []conform.Suite
	for _, controlled := range []bool{false, true} {
		suites = append(suites, conform.Suite{
			Name:      fmt.Sprintf("typed library memo.put (controlled=%v)", controlled),
			Ops:       conform.PutOps,
			LazyEdits: true,
			New:       func(c ref.Config) conform.Impl { return newPutMachine(c, controlled, taken) },
		})
	}
	return suites
}

func TestExecConformancePut(t *testing.T) {
	taken := 0
	for _, s := range putSuites(&taken) {
		for _, c := range conform.PutCases() {
			taken = 0
			if skipped, err := conform.Run(s, c); err != nil || skipped {
				t.Errorf("%s: skipped %v, %v", c.Func.Name, skipped, err)
			} else if taken == 0 {
				t.Errorf("%s: %s: memo.put left every store, so the case ran the drafts alone", s.Name, c.Func.Name)
			}
		}
	}
}

// TestExecConformancePutDetectsBrokenLib is the negative control: the typed library with the arguments of memo.put
// changed, as a wrong line of the printer would change them, fails a case.
func TestExecConformancePutDetectsBrokenLib(t *testing.T) {
	for name, edit := range map[string]func(m putMachine, args []any){
		"the end and the far position are swapped": func(_ putMachine, a []any) { a[6], a[9] = a[9], a[6] },
		"the present set is ignored":               func(_ putMachine, a []any) { a[4] = &ctxBox{} },
		"the variables are ignored":                func(m putMachine, a []any) { a[3] = m.Values(0) },
		"the silent context is lost":               func(_ putMachine, a []any) { a[7] = false },
		"the outcome is lost":                      func(_ putMachine, a []any) { a[5] = true },
		"the value is lost":                        func(_ putMachine, a []any) { a[8] = nil },
		"the level is lost":                        func(_ putMachine, a []any) { a[2] = int64(0) },
		"the expectations are lost":                func(m putMachine, a []any) { a[10] = m.kept.handle(nil) },
	} {
		t.Run(name, func(t *testing.T) {
			s := putSuites(new(int))[0]
			s.New = func(c ref.Config) conform.Impl {
				return brokenPut{newPutMachine(c, false, new(int)).(putMachine), edit}
			}
			for _, c := range conform.PutCases() {
				if _, err := conform.Run(s, c); err != nil {
					return
				}
			}
			t.Fatal("no case detected the broken library")
		})
	}
}

// brokenPut is the typed library whose memo.put gets the arguments that edit leaves.
type brokenPut struct {
	putMachine
	edit func(m putMachine, args []any)
}

func (b brokenPut) Call(o *code.Op, args []any) []any {
	if o.Name == "memo.put" {
		args = slices.Clone(args)
		b.edit(b.putMachine, args)
	}
	return b.putMachine.Call(o, args)
}
