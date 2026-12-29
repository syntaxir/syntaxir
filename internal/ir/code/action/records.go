package action

import (
	"fmt"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
)

// Records reports whether an evaluation of f, a function of an action site of the module m, may record a
// value among the values made (the component Made) other than the struct that is the action's result
// (New.Final), which its rule finishes with its own range: a rule whose action records must forget the
// values when the action ends. It follows the declared effects of the operations (code.Op.Writes) through
// the functions that f calls, so that an operation counts by what it declares and by nothing else; an
// application and a callee that m does not declare may record. A branch that the constant arguments of a
// call decide counts only where it is taken: a read of a capture never reaches the zero value of a field.
func Records(m *code.Module, f *code.Func) bool {
	r := &recorder{m: m, final: finalStructs(f), seen: map[string]bool{}}
	return r.fn(f, nil)
}

// finalStructs returns the locals of f that hold the struct of a literal that is the action's result.
func finalStructs(f *code.Func) []string {
	var out []string
	code.Walk(f.Body, func(st code.Stmt) {
		if l, ok := st.(*code.Let); ok && len(l.Names) == 1 {
			if c, ok := l.Value.(*code.Call); ok && c.Callee == OpActionStruct && isFinal(c) {
				out = append(out, l.Names[0])
			}
		}
	}, nil)
	return out
}

// isFinal reports whether c makes the struct of a literal that is the action's result.
func isFinal(c *code.Call) bool {
	n, ok := c.Imm.(New)
	return ok && n.Final
}

// recorder finds a reachable call that records a value.
type recorder struct {
	m     *code.Module
	final []string
	// seen holds the functions entered, each with the constants of its parameters: one that is entered
	// already adds nothing.
	seen map[string]bool
}

// fn reports whether a reachable call of f records, with the parameters in consts constant.
func (r *recorder) fn(f *code.Func, consts map[string]*code.Const) bool {
	key := f.Name
	for _, p := range f.Params {
		key += ","
		if c := consts[p.Name]; c != nil {
			key += fmt.Sprint(c.Value)
		}
	}
	if r.seen[key] {
		return false
	}
	r.seen[key] = true
	w := &recordWalk{r: r, consts: consts, exits: map[string]bool{}}
	w.block(f.Body, true)
	return w.found
}

// recordWalk walks the body of one function.
type recordWalk struct {
	r      *recorder
	consts map[string]*code.Const
	// exits holds the labels that a reachable statement exits.
	exits map[string]bool
	found bool
}

// block walks b, reachable if live, and reports whether the point after it is reachable.
func (w *recordWalk) block(b *code.Block, live bool) bool {
	if b == nil {
		return live
	}
	for _, st := range b.Stmts {
		if !live {
			break
		}
		live = w.stmt(st)
	}
	return live || b.Label != "" && w.exits[b.Label]
}

// stmt walks the reachable statement st and reports whether the point after it is reachable.
func (w *recordWalk) stmt(st code.Stmt) bool {
	switch st := st.(type) {
	case *code.Block:
		return w.block(st, true)
	case *code.Loop:
		w.set(st.Init)
		w.expr(st.Cond)
		w.block(st.Body, true)
		w.set(st.Post)
	case *code.If:
		w.set(st.Init)
		w.expr(st.Cond)
		if c, ok := w.value(st.Cond); ok {
			if c.Value.(bool) {
				return w.block(st.Then, true)
			}
			return w.block(st.Else, true)
		}
		then, other := w.block(st.Then, true), w.block(st.Else, true)
		return then || other
	case *code.Set:
		w.set(st)
	case *code.Let:
		w.expr(st.Value)
	case *code.Do:
		if !w.madeFinal(st.Call) {
			w.expr(st.Call)
		}
	case *code.Protect:
		live := w.block(st.Body, true)
		w.block(st.Finally, true)
		return live
	case *code.Assert:
		w.expr(st.Cond)
	case *code.Return:
		for _, v := range st.Values {
			w.expr(v)
		}
		return false
	case *code.Exit:
		w.exits[st.Label] = true
		return false
	case *code.Break, *code.Continue:
		return false
	}
	return true
}

// madeFinal reports whether c records the struct that is the action's result.
func (w *recordWalk) madeFinal(c *code.Call) bool {
	if c.Callee != MadeFunc || len(c.Args) < 2 {
		return false
	}
	n, ok := c.Args[1].(*code.Local)
	return ok && slices.Contains(w.r.final, n.Name)
}

func (w *recordWalk) set(s *code.Set) {
	if s != nil {
		for _, v := range s.Values {
			w.expr(v)
		}
	}
}

// expr looks for calls that record in x.
func (w *recordWalk) expr(x code.Expr) {
	switch x := x.(type) {
	case *code.Unary:
		w.expr(x.X)
	case *code.Binary:
		w.expr(x.X)
		w.expr(x.Y)
	case *code.Convert:
		w.expr(x.X)
	case *code.Call:
		for _, a := range x.Args {
			w.expr(a)
		}
		w.found = w.found || w.call(x)
	}
}

// call reports whether the call c itself records.
func (w *recordWalk) call(c *code.Call) bool {
	if c.Fn != nil {
		return true
	}
	if o := w.r.m.Op(c.Callee); o != nil {
		return slices.Contains(o.Writes, Made) && !(strings.HasPrefix(o.Name, OpActionNew) && isFinal(c))
	}
	f := w.r.m.Func(c.Callee)
	if f == nil || len(c.Args) != len(f.Params) {
		return true
	}
	assigned := map[string]bool{}
	code.Walk(f.Body, func(st code.Stmt) {
		if s, ok := st.(*code.Set); ok {
			for _, d := range s.Dst {
				assigned[d.Name] = assigned[d.Name] || !d.Reg
			}
		}
	}, nil)
	consts := map[string]*code.Const{}
	for i, p := range f.Params {
		if v, ok := w.value(c.Args[i]); ok && !assigned[p.Name] {
			consts[p.Name] = v
		}
	}
	return w.r.fn(f, consts)
}

// value returns the value of x if the constant parameters decide it.
func (w *recordWalk) value(x code.Expr) (*code.Const, bool) {
	switch x := x.(type) {
	case *code.Local:
		c := w.consts[x.Name]
		return c, c != nil
	case *code.Unary:
		if c, ok := w.value(x.X); ok {
			return code.Fold(&code.Unary{Op: x.Op, X: c})
		}
		return nil, false
	case *code.Binary:
		a, ok1 := w.value(x.X)
		b, ok2 := w.value(x.Y)
		if ok1 && ok2 {
			return code.Fold(&code.Binary{Op: x.Op, X: a, Y: b})
		}
		return nil, false
	}
	return code.Fold(x)
}
