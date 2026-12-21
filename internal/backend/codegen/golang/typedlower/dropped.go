package typedlower

import (
	"maps"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
)

// dropped returns the joins of the module that hold a string node type, are not held (code.StaticType.Held), and
// of which a function may drop a value on a way that the parse goes on from: some way from an assignment of a
// local of the join, other than of null, reaches another assignment of the local, a return, the end of a body
// that gives the value of another local (prim.Attrs.Result), or an exit where the function fails that the parse
// may go on from (final), without reading the local. A value that no such way drops is read wherever the parse
// goes on, so a node made where a register takes it is one that a read would make (Representation Selection
// rule 3).
func (l *lowering) dropped() map[string]bool {
	out := map[string]bool{}
	final := l.final()
	for _, f := range l.m.Funcs {
		names := map[string]string{}
		for _, p := range f.Locals {
			if s := l.m.Static(p.Type.Handle); p.Type.Kind == code.KStatic && s != nil && !s.Held && l.m.HoldsString(s) {
				names[p.Name] = s.Name
			}
		}
		if len(names) == 0 {
			continue
		}
		// The body runs to its end where the function succeeds, and leaves by its label where it fails.
		d := &drops{names: names, leave: map[string]pending{}, out: out}
		end := pending{}
		for _, st := range f.Body.Stmts {
			end = d.stmt(st, end)
		}
		if a := prim.AttrsOf(f); a != nil && end != nil {
			end = d.read(code.L(a.Result), end)
		}
		d.drop(end)
		if !final[f] {
			d.drop(d.leave[f.Body.Label])
		}
	}
	return out
}

// final returns the flat rule bodies of the module whose failure fails the parse: every call of the rule is the
// call of a branch (checked) in a final body that leaves the body where it fails, and so the parse goes on from
// no way that a failure of the body takes. The body of a rule that no function calls, such as the start rule,
// is final; the bodies of the other functions are not.
func (l *lowering) final() map[*code.Func]bool {
	final, body := map[*code.Func]bool{}, map[int]*code.Func{}
	for i, s := range l.t.Plan.Funcs {
		if s.Form == lowerdata.Flat && s.Key == (plandata.Key{Use: plandata.RuleBody, Rule: s.Key.Rule}) {
			final[l.m.Funcs[i]], body[s.Key.Rule] = true, l.m.Funcs[i]
		}
	}
	for changed := true; changed; {
		changed = false
		for _, g := range l.m.Funcs {
			for rule, fails := range failingCalls(g) {
				if f := body[rule]; f != nil && final[f] && !(fails && final[g]) {
					final[f], changed = false, true
				}
			}
		}
	}
	return final
}

// failingCalls returns the rules that the function f calls, each with whether every call of it is that of a
// branch (checked) which leaves f where the call fails: by an exit to the label of the body.
func failingCalls(f *code.Func) map[int]bool {
	out := map[int]bool{}
	branch := map[*code.Call]bool{}
	var labels []string
	var visit func(b *code.Block)
	stmt := func(s code.Stmt) {
		switch s := s.(type) {
		case *code.Block:
			visit(s)
		case *code.Loop:
			labels = append(labels, s.Label)
			visit(s.Body)
			labels = labels[:len(labels)-1]
		case *code.If:
			if c := checked(s); c != nil {
				x, ok := s.Then.Stmts[len(s.Then.Stmts)-1].(*code.Exit)
				branch[c] = ok && x.Label == f.Body.Label && f.Body.Label != "" && !slices.Contains(labels, x.Label)
			}
			visit(s.Then)
			visit(s.Else)
		case *code.Protect:
			visit(s.Body)
			visit(s.Finally)
		}
	}
	visit = func(b *code.Block) {
		if b == nil {
			return
		}
		labels = append(labels, b.Label)
		for _, s := range b.Stmts {
			stmt(s)
		}
		labels = labels[:len(labels)-1]
	}
	for _, s := range f.Body.Stmts {
		stmt(s)
	}
	code.Walk(f.Body, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && c.Callee == prim.OpCallRule {
			rule := c.Imm.(prim.RuleCall).Rule
			fails, seen := out[rule]
			out[rule] = branch[c] && (fails || !seen)
		}
	})
	return out
}

// pending holds the locals whose values some way to a point leaves unread since their assignment; a nil
// pending is that of a point that no way reaches.
type pending map[string]bool

// join returns the pending locals of a point that the ways of x and y reach.
func join(x, y pending) pending {
	if x == nil {
		return y
	}
	if y == nil {
		return x
	}
	out := maps.Clone(x)
	maps.Copy(out, y)
	return out
}

type drops struct {
	// names holds the static types of the locals of the joins, by name.
	names map[string]string
	// leave holds the pending locals of the ways that leave a block or a loop by its label, and, under the
	// label with a suffix, of those that continue the loop.
	leave map[string]pending
	out   map[string]bool
}

func (d *drops) to(label string, s pending) {
	if s != nil {
		d.leave[label] = join(d.leave[label], maps.Clone(s))
	}
}

// drop records the joins of the locals of s, whose values are dropped.
func (d *drops) drop(s pending) {
	for n := range s {
		d.out[d.names[n]] = true
	}
}

// read returns s without the locals that e reads.
func (d *drops) read(e code.Expr, s pending) pending {
	if e == nil || len(s) == 0 {
		return s
	}
	s = maps.Clone(s)
	code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: e}}}, nil, func(e code.Expr) {
		if l, ok := e.(*code.Local); ok {
			delete(s, l.Name)
		}
	})
	return s
}

// set returns the pending locals after the assignment st, whose first place keeps its value if first is
// false.
func (d *drops) set(st *code.Set, s pending, first bool) pending {
	if st == nil || s == nil {
		return s
	}
	for _, v := range st.Values {
		s = d.read(v, s)
	}
	s = maps.Clone(s)
	for i, p := range st.Dst {
		if p.Reg || d.names[p.Name] == "" {
			continue
		}
		if s[p.Name] {
			d.out[d.names[p.Name]] = true
		}
		delete(s, p.Name)
		if (i > 0 || first) && !(len(st.Values) == len(st.Dst) && isNull(st.Values[i])) {
			s[p.Name] = true
		}
	}
	return s
}

// block returns the pending locals at the end of b, entered with s, with the ways that exit it by its label.
func (d *drops) block(b *code.Block, s pending) pending {
	if b == nil {
		return s
	}
	var outer pending
	if b.Label != "" {
		outer = d.leave[b.Label]
		delete(d.leave, b.Label)
	}
	for _, st := range b.Stmts {
		s = d.stmt(st, s)
	}
	if b.Label != "" {
		s = join(s, d.leave[b.Label])
		if d.leave[b.Label] = outer; outer == nil {
			delete(d.leave, b.Label)
		}
	}
	return s
}

func (d *drops) stmt(st code.Stmt, s pending) pending {
	switch st := st.(type) {
	case *code.Block:
		return d.block(st, s)
	case *code.Loop:
		return d.loop(st, s)
	case *code.If:
		if checked(st) != nil {
			// The call assigns its value only where it succeeds; where it fails, the local keeps no value.
			then := d.set(st.Init, s, false)
			return join(d.block(st.Then, d.read(st.Cond, then)), d.block(st.Else, d.read(st.Cond, d.set(st.Init, s, true))))
		}
		s = d.read(st.Cond, d.set(st.Init, s, true))
		return join(d.block(st.Then, s), d.block(st.Else, s))
	case *code.Set:
		return d.set(st, s, true)
	case *code.Let:
		s = d.read(st.Value, s)
		for _, n := range st.Names {
			if d.names[n] != "" && s != nil {
				s = maps.Clone(s)
				s[n] = true
			}
		}
		return s
	case *code.Do:
		return d.read(st.Call, s)
	case *code.Assert:
		return d.read(st.Cond, s)
	case *code.Return:
		for _, v := range st.Values {
			s = d.read(v, s)
		}
		d.drop(s)
		return nil
	case *code.Exit:
		d.to(st.Label, s)
		return nil
	case *code.Break:
		d.to(st.Label, s)
		return nil
	case *code.Continue:
		d.to(st.Label+continued, s)
		return nil
	case *code.Protect:
		s = d.block(st.Body, s)
		d.drop(d.block(st.Finally, s))
		return nil
	}
	return s
}

// loop returns the pending locals after the loop st, entered with s. Those at its head are the least that the
// entry and the ways around the loop give.
func (d *drops) loop(st *code.Loop, s pending) pending {
	s = d.set(st.Init, s, true)
	if s == nil {
		return nil
	}
	head := maps.Clone(s)
	for {
		delete(d.leave, st.Label)
		delete(d.leave, st.Label+continued)
		cond := d.read(st.Cond, head)
		end := d.block(st.Body, maps.Clone(cond))
		end = d.set(st.Post, join(end, d.leave[st.Label+continued]), true)
		next := join(head, end)
		if len(next) == len(head) {
			break
		}
		head = next
	}
	after := d.leave[st.Label]
	delete(d.leave, st.Label)
	delete(d.leave, st.Label+continued)
	if st.Cond != nil {
		after = join(after, d.read(st.Cond, head))
	}
	return after
}
