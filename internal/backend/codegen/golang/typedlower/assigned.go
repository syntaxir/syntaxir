package typedlower

import (
	"maps"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// unassigned returns the locals of names that some read of f may read before an assignment of a value
// other than null: the locals that are not assigned on every way from the entry to each read. The first
// result of a rule call that checked describes is assigned only where the call succeeds. A function with
// a protected body gives every name.
func unassigned(f *code.Func, names map[string]bool) map[string]bool {
	a := &assigned{names: names, unset: map[string]bool{}, leave: map[string]state{}}
	a.block(f.Body, state{})
	return a.unset
}

// unwritten returns the locals of names that some read of f may read after a call for which called holds failed
// and before the next assignment: those whose value at the read depends on what a failed call leaves in the place of
// its value. A body that runs to its end reads its result there; one that leaves by its label fails and reads nothing. A
// function with a protected body gives every name.
func unwritten(f *code.Func, names map[string]bool, called func(*code.Call) bool) map[string]bool {
	a := &assigned{names: names, called: called, unset: map[string]bool{}, leave: map[string]state{}}
	end := state(maps.Clone(names))
	for _, st := range f.Body.Stmts {
		end = a.stmt(st, end)
	}
	if p := prim.AttrsOf(f); p != nil {
		a.read(code.L(p.Result), end)
	}
	return a.unset
}

// state holds the locals assigned at a point; a nil state is that of a point that no way reaches.
type state map[string]bool

// meet returns the state of a point that the ways of x and y reach.
func meet(x, y state) state {
	if x == nil {
		return y
	}
	if y == nil {
		return x
	}
	out := state{}
	for n := range x {
		if y[n] {
			out[n] = true
		}
	}
	return out
}

type assigned struct {
	names, unset map[string]bool
	// called, if not nil, holds for the calls whose failure leaves the place of their value unassigned (unwritten).
	// Then null is a value as any other. Otherwise each call that checked describes does.
	called func(*code.Call) bool
	// leave holds the state of the ways that leave a block or a loop by its label, and, under the label
	// with a suffix, of those that continue the loop.
	leave map[string]state
}

const continued = "\x00continue"

func (a *assigned) to(label string, s state) {
	if s != nil {
		a.leave[label] = meet(a.leave[label], maps.Clone(s))
	}
}

// read records the names that e reads unassigned in s.
func (a *assigned) read(e code.Expr, s state) {
	if e == nil || s == nil {
		return
	}
	code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: e}}}, nil, func(e code.Expr) {
		if l, ok := e.(*code.Local); ok && a.names[l.Name] && !s[l.Name] {
			a.unset[l.Name] = true
		}
	})
}

// set returns the state after the assignment st.
func (a *assigned) set(st *code.Set, s state) state {
	if st == nil || s == nil {
		return s
	}
	for _, v := range st.Values {
		a.read(v, s)
	}
	s = maps.Clone(s)
	for i, d := range st.Dst {
		if d.Reg || !a.names[d.Name] {
			continue
		}
		if len(st.Values) == len(st.Dst) && a.called == nil && isNull(st.Values[i]) {
			delete(s, d.Name)
		} else {
			s[d.Name] = true
		}
	}
	return s
}

// block returns the state at the end of b, entered in the state s, with the ways that exit it by its label.
func (a *assigned) block(b *code.Block, s state) state {
	if b == nil {
		return s
	}
	var outer state
	if b.Label != "" {
		outer = a.leave[b.Label]
		delete(a.leave, b.Label)
	}
	for _, st := range b.Stmts {
		s = a.stmt(st, s)
	}
	if b.Label != "" {
		s = meet(s, a.leave[b.Label])
		if a.leave[b.Label] = outer; outer == nil {
			delete(a.leave, b.Label)
		}
	}
	return s
}

func (a *assigned) stmt(st code.Stmt, s state) state {
	switch st := st.(type) {
	case *code.Block:
		return a.block(st, s)
	case *code.Loop:
		return a.loop(st, s)
	case *code.If:
		then := a.set(st.Init, s)
		after := then
		if c := checked(st); c != nil && s != nil && (a.called == nil || a.called(c)) {
			then = maps.Clone(then)
			delete(then, st.Init.Dst[0].Name)
		}
		a.read(st.Cond, after)
		return meet(a.block(st.Then, then), a.block(st.Else, after))
	case *code.Set:
		return a.set(st, s)
	case *code.Let:
		a.read(st.Value, s)
	case *code.Do:
		a.read(st.Call, s)
	case *code.Assert:
		a.read(st.Cond, s)
	case *code.Return:
		for _, v := range st.Values {
			a.read(v, s)
		}
		return nil
	case *code.Exit:
		a.to(st.Label, s)
		return nil
	case *code.Break:
		a.to(st.Label, s)
		return nil
	case *code.Continue:
		a.to(st.Label+continued, s)
		return nil
	case *code.Protect:
		maps.Copy(a.unset, a.names)
		return nil
	}
	return s
}

// loop returns the state after the loop st, entered in the state s. The state at its head is the greatest
// that the entry and the ways around the loop give.
func (a *assigned) loop(st *code.Loop, s state) state {
	s = a.set(st.Init, s)
	if s == nil {
		return nil
	}
	head := maps.Clone(s)
	// The reads of a round before the last one are recorded only once the state at the head is settled.
	unset := a.unset
	for {
		a.unset = maps.Clone(unset)
		delete(a.leave, st.Label)
		delete(a.leave, st.Label+continued)
		a.read(st.Cond, head)
		end := a.block(st.Body, maps.Clone(head))
		end = a.set(st.Post, meet(end, a.leave[st.Label+continued]))
		next := meet(head, end)
		if len(next) == len(head) {
			break
		}
		head = next
	}
	after := a.leave[st.Label]
	delete(a.leave, st.Label)
	delete(a.leave, st.Label+continued)
	if st.Cond != nil {
		after = meet(after, head)
	}
	return after
}
