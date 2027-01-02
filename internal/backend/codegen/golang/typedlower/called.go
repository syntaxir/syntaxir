package typedlower

import (
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
)

// Lists between rules. A rule whose value is a list that its callers read only for its elements (a list
// rule) leaves the elements on the scratch stack and returns their range. It can if it is a flat rule
// without a memo and without threshold entries, which would outlive the elements, if the end of its body
// gives the list in the form of a part or of an action that has a function of lists, and if each of its
// calls gives a part of a rule that gathers. Any other rule of such a type returns the list of the
// runtime.

// listRule returns the list rule that the flat rule f of the ID id may be, or nil if its form excludes it.
func (l *lowering) listRule(id int, f *code.Func) *typedRule {
	r := l.t.IR.M.Rules[id]
	static := l.m.Static(r.List)
	p := r.Policy
	if static == nil || !static.IsList() || p.Memo && !p.Transient || p.Threshold || p.Step || slices.Contains(l.t.IR.M.Starts, id) {
		return nil
	}
	end, ok := endOf(f, prim.AttrsOf(f), l.lists)
	if !ok || end.action != nil && !tval.GivesRange(end.action) {
		return nil
	}
	return &typedRule{f: f, static: static, end: end, lists: end.action, list: true}
}

// settleLists drops the list rules that cannot leave their elements on a scratch stack, or of which some
// call is no part of a rule that gathers, and returns the rewritings of the typed rules and the list rules
// that can gather.
func (l *lowering) settleLists() map[*typedRule]*gatherer {
	calls := map[int]int{}
	for _, f := range l.m.Funcs {
		code.Walk(f.Body, nil, func(e code.Expr) {
			if c, ok := e.(*code.Call); ok && c.Callee == prim.OpCallRule {
				calls[c.Imm.(prim.RuleCall).Rule]++
			}
		})
	}
	for {
		plans := map[*typedRule]*gatherer{}
		parts := map[int]int{}
		for _, rules := range []map[int]*typedRule{l.typed, l.listRules} {
			for _, r := range rules {
				if w := l.gather(r); w != nil {
					plans[r] = w
					for id, n := range w.calls {
						parts[id] += n
					}
				}
			}
		}
		dropped := false
		for id, r := range l.listRules {
			if plans[r] == nil || parts[id] == 0 || parts[id] != calls[id] {
				delete(l.listRules, id)
				dropped = true
			}
		}
		if !dropped {
			return plans
		}
	}
}

// flow is the way of a range from the calls of list rules to the local that gives a part: the locals that
// hold it.
type flow struct {
	locals map[string]bool
	// first, call and last are the statements of the body that mention the first of the locals, make the
	// calls, and mention the last of them before the part is read.
	first, call, last int
	// null reports an assignment of null, and rules counts the calls by their rules.
	null  bool
	rules map[int]int
}

// flowOf returns the flow to the local name, which is read once, at the end of the body: every local that
// it is a copy of, if each takes nothing but the values of calls of list rules whose stack is that of
// list, copies of the others and null, and if all the calls are in one statement of the body and none in a
// loop.
func (w *gatherer) flowOf(name, list string) (flow, bool) {
	x := flow{locals: map[string]bool{name: true}, first: -1, call: -1, rules: map[int]int{}}
	sets := func(fn func(d code.Place, v code.Expr, c *code.Call, single bool)) {
		code.Walk(w.f.Body, func(s code.Stmt) {
			set, ok := s.(*code.Set)
			if !ok {
				return
			}
			c := ruleCall(set)
			for i, d := range set.Dst {
				switch {
				case d.Reg:
				case c != nil && i == 0:
					fn(d, nil, c, false)
				case len(set.Values) == len(set.Dst):
					fn(d, set.Values[i], nil, len(set.Dst) == 1)
				default:
					fn(d, nil, nil, false)
				}
			}
		}, nil)
	}
	for grew := true; grew; {
		grew = false
		sets(func(d code.Place, v code.Expr, _ *code.Call, _ bool) {
			if y, ok := v.(*code.Local); ok && d.Name != "" && x.locals[d.Name] != x.locals[y.Name] {
				x.locals[d.Name], x.locals[y.Name] = true, true
				grew = true
			}
		})
	}
	ok, copies := true, 0
	sets(func(d code.Place, v code.Expr, c *code.Call, single bool) {
		if !x.locals[d.Name] {
			return
		}
		_, isLocal := v.(*code.Local)
		switch {
		case c != nil:
			id := c.Imm.(prim.RuleCall).Rule
			r := w.l.listRules[id]
			ok = ok && r != nil && r.static.Name == list
			x.rules[id]++
		case !single:
			ok = false
		case isLocal:
			copies++
		case v != nil && isNull(v):
			x.null = true
		default:
			ok = false
		}
	})
	if !ok || len(x.rules) == 0 {
		return flow{}, false
	}
	reads := 0
	for n := range x.locals {
		if !slices.Contains(w.a.Vars, n) || w.typeOf(n) != code.THandle(prim.TValue) {
			return flow{}, false
		}
		reads += w.reads(n)
	}
	if reads != copies+1 {
		return flow{}, false
	}
	for i, s := range w.f.Body.Stmts[:w.end.at] {
		mentions, calls, looped, late := false, false, false, false
		code.Walk(&code.Block{Stmts: []code.Stmt{s}}, func(s code.Stmt) {
			if set, ok := s.(*code.Set); ok {
				for k, d := range set.Dst {
					if !d.Reg && x.locals[d.Name] {
						mentions = true
						late = late || x.call >= 0 && len(set.Values) == len(set.Dst) && isNull(set.Values[k])
					}
				}
				calls = calls || x.calls(set)
			}
			if loop, ok := s.(*code.Loop); ok {
				code.Walk(loop.Body, func(s code.Stmt) {
					set, ok := s.(*code.Set)
					looped = looped || ok && x.calls(set)
				}, nil)
			}
		}, nil)
		if looped || late || calls && x.call >= 0 {
			return flow{}, false
		}
		if calls {
			x.call = i
		}
		if mentions {
			if x.first < 0 {
				x.first = i
			}
			x.last = i
		}
	}
	return x, x.call >= 0
}

// calls reports whether the assignment s gives a local of the flow the value of a call.
func (x *flow) calls(s *code.Set) bool {
	return ruleCall(s) != nil && !s.Dst[0].Reg && x.locals[s.Dst[0].Name]
}

// typeOf returns the type of the local name.
func (w *gatherer) typeOf(name string) code.Type {
	for _, p := range w.f.Locals {
		if p.Name == name {
			return p.Type
		}
	}
	return code.Type{}
}

// carried makes the locals of the flow x hold ranges of the stack of list. Null, and what a local holds
// that nothing assigned, is the empty range at mark, the height before the call. A range that a failed way
// leaves on the stack goes where the local takes back the range that it had before: the stack is cut to
// the end of that. It returns the statements that give the locals their first ranges.
func (w *gatherer) carried(x flow, name, list, mark string) []code.Stmt {
	direct := map[string]bool{}
	for i := range w.f.Locals {
		if x.locals[w.f.Locals[i].Name] {
			w.f.Locals[i].Type = code.TRange(list)
		}
	}
	code.Walk(w.f.Body, func(s code.Stmt) {
		if set, ok := s.(*code.Set); ok && x.calls(set) {
			direct[set.Dst[0].Name] = true
			c := ruleCall(set)
			imm := c.Imm.(prim.RuleCall)
			imm.Static = list
			c.Imm = imm
		}
	}, nil)
	empty := func(name string) code.Stmt {
		return code.Assign(name, code.C(tval.OpRange, code.L(w.scratch), code.L(mark)))
	}
	for i, s := range w.f.Body.Stmts[:w.end.at] {
		b := &code.Block{Stmts: []code.Stmt{s}}
		code.EachList(b, func(stmts []code.Stmt) []code.Stmt {
			var out []code.Stmt
			for _, s := range stmts {
				set, ok := s.(*code.Set)
				if !ok || len(set.Dst) != 1 || set.Dst[0].Reg || !x.locals[set.Dst[0].Name] || len(set.Values) != 1 || ruleCall(set) != nil {
					out = append(out, s)
					continue
				}
				name := set.Dst[0].Name
				from, isLocal := set.Values[0].(*code.Local)
				switch {
				case !isLocal:
					if i == x.call {
						out = append(out, w.cut(mark))
					}
					out = append(out, empty(name))
				case i == x.call && !direct[from.Name]:
					out = append(out, s, &code.Do{Call: code.C(tval.OpCut, code.L(w.scratch), code.C(tval.OpEnd, code.L(name)))})
				default:
					out = append(out, s)
				}
			}
			return out
		})
		if len(b.Stmts) == 1 {
			w.f.Body.Stmts[i] = b.Stmts[0]
		} else {
			w.instead[i] = b.Stmts
		}
	}
	var all, out []code.Stmt
	for i, s := range w.f.Body.Stmts[:w.end.at] {
		if in, ok := w.instead[i]; ok {
			all = append(all, in...)
		} else {
			all = append(all, s)
		}
	}
	unset := unassigned(&code.Func{Body: &code.Block{Stmts: append(all, &code.Assert{Cond: code.L(name)})}}, x.locals)
	for _, p := range w.f.Locals {
		if unset[p.Name] {
			out = append(out, empty(p.Name))
		}
	}
	return out
}
