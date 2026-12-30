package typedlower

import (
	"slices"
	"strconv"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
)

// gather makes the typed rule r put the elements of the lists of its action on their scratch stacks, if
// the action has a function that takes them from there (listVariant) and the body of the rule gives each
// part in the form that this needs: at the top level of the body, in the order in which the lists hold
// them, a capture that is one element, or a captured repetition. The elements go on the stack where the
// rule matches them, except the single elements that can go there just before the action (pushes): those
// stay in the registers of their captures until then, since the rule can still fail and nested rules
// would each have theirs on the stack. Every way that leaves the rule after the first push cuts
// the stack to its height before it, and the values that nothing reads then (the lists of the runtime)
// go. It returns nil if it cannot; then r keeps the typed function that takes values. A list rule
// (listRule) leaves the elements of its list there, and the elements of a captured list may be those
// that a call of a list rule left. It changes nothing: commit does.
func (l *lowering) gather(r *typedRule) *gatherer {
	if r.lists == nil && !r.list {
		return nil
	}
	a := prim.AttrsOf(r.f)
	w := &gatherer{l: l, f: code.CloneFunc(r.f), a: a, vars: slices.Clone(a.Vars), before: map[int][]code.Stmt{}, instead: map[int][]code.Stmt{}, entry: map[string]entry{}, calls: map[int]int{}}
	variants := l.variants
	if r.list {
		variants = l.lists
	}
	var ok bool
	if w.end, ok = endOf(w.f, a, variants); !ok {
		return nil
	}
	at := w.end.at
	tail := slices.Clone(w.f.Body.Stmts[at:])
	if r.lists != nil {
		atMatch, atEnd := pushes(tval.Lists(r.lists))
		for i, p := range slices.Concat(atMatch, atEnd) {
			act := w.end.eval.Imm.(prim.Action)
			k := slices.Index(act.Names, p.Name)
			if k < 0 || k+1 >= len(w.end.eval.Args) {
				return nil
			}
			c, ok := w.end.eval.Args[k+1].(*code.Local)
			if !ok || !w.part(p, c.Name, i >= len(atMatch)) {
				return nil
			}
			w.end.eval.Args[k+1] = code.Null(code.THandle(prim.TValue)) // the part takes the place of the capture
		}
	} else {
		if !w.part(tval.Part{List: r.static.Name, Whole: true}, w.end.pass, false) {
			return nil
		}
		tail = []code.Stmt{code.Assign(a.Result, code.L(w.parts[""]))}
	}
	if !r.list {
		w.after = w.cuts(at + len(tail))
	}
	w.f.Body.Stmts = append(append(w.body(), w.ends...), tail...)
	w.dead()
	for _, name := range w.gone {
		if w.reads(name) > 0 {
			return nil
		}
	}
	w.prune()
	w.end.at = len(w.f.Body.Stmts) - len(tail)
	w.end.action = r.lists
	return w
}

// pushes returns the parts of the lists that go on the stacks at their match and those that go there just before the
// action, both in the order of the pushes, so that the elements of each list are contiguous and in their order.
//
// A list of single elements goes there whole at the end, above every other list of its type. In a list with a
// repetition or a captured list, only the single elements after the last of these can wait, and only if no later list
// of the type has one too, whose elements would come between.
func pushes(lists [][]tval.Part) (atMatch, atEnd []tval.Part) {
	var single []tval.Part
	for i, parts := range lists {
		k := len(parts)
		for k > 0 && parts[k-1].One {
			k--
		}
		if k == 0 {
			single = append(single, parts...)
			continue
		}
		between := func(p tval.Part) bool { return p.List == parts[0].List && !p.One }
		if slices.ContainsFunc(slices.Concat(lists[i+1:]...), between) {
			k = len(parts)
		}
		atMatch = append(atMatch, parts[:k]...)
		atEnd = append(atEnd, parts[k:]...)
	}
	return atMatch, append(atEnd, single...)
}

// commit makes r the rule that w rewrote.
func (w *gatherer) commit(r *typedRule) {
	r.end, r.cuts = w.end, w.after
	r.f.Body, r.f.Locals, w.a.Vars = w.f.Body, w.f.Locals, w.vars
	r.parts, r.scratch = w.parts, w.scratch
}

// entry is the height of a scratch stack before the first element of a rule: the local that holds it, and the
// statement of the body after which it does.
type entry struct {
	mark string
	at   int
	// inside reports that the statement itself may leave the rule after it pushed elements.
	inside bool
}

// gatherer rewrites the body of one rule for gather.
type gatherer struct {
	l   *lowering
	f   *code.Func
	a   *prim.Attrs
	end ending
	// vars are the variables of the function, and next the number of the last local added.
	vars []string
	next int
	// before and instead are the statements put before and in place of those of the body, by index.
	before, instead map[int][]code.Stmt
	// ends are the statements put between the body and the action: the pushes of the elements that wait in registers.
	ends []code.Stmt
	// entry holds the entry heights, types the list types in the order of their first parts, and last the
	// statement at which the last part so far of a list type ends.
	entry map[string]entry
	types []string
	last  map[string]int
	// parts are the locals of the ranges of the parts by their captures, scratch that of the storage, and
	// gone the locals that nothing may read in the rewritten body.
	parts   map[string]string
	scratch string
	gone    []string
	// calls counts the calls of list rules that give the parts, by rule, and after are the statements that
	// drop the elements at the end of the rule.
	calls map[int]int
	after []code.Stmt
}

// local declares a new local of the type t. The prefix is none that a target gives its functions (ls, lm,
// lr), so that no local hides one that the body calls.
func (w *gatherer) local(prefix string, t code.Type) string {
	for {
		w.next++
		name := prefix + strconv.Itoa(w.next)
		if !slices.ContainsFunc(w.f.Locals, func(p code.Param) bool { return p.Name == name }) {
			w.f.Locals = append(w.f.Locals, code.P(name, t))
			w.vars = append(w.vars, name)
			return name
		}
	}
}

// reads returns how often the body reads the local name.
func (w *gatherer) reads(name string) int {
	n := 0
	code.Walk(w.f.Body, nil, func(e code.Expr) {
		if x, ok := e.(*code.Local); ok && x.Name == name {
			n++
		}
	})
	return n
}

// assigned returns the index of the statement of the top level of the body that assigns the local name and the
// value, if it is the one that does, in the body or nested.
func (w *gatherer) assigned(name string) (int, code.Expr) {
	n := 0
	code.Walk(w.f.Body, func(s code.Stmt) {
		if set, ok := s.(*code.Set); ok {
			for _, d := range set.Dst {
				if !d.Reg && d.Name == name {
					n++
				}
			}
		}
	}, nil)
	if n != 1 {
		return -1, nil
	}
	for i, s := range w.f.Body.Stmts[:w.end.at] {
		if set, ok := s.(*code.Set); ok && len(set.Dst) == len(set.Values) {
			for k, d := range set.Dst {
				if !d.Reg && d.Name == name {
					return i, set.Values[k]
				}
			}
		}
	}
	return -1, nil
}

// part makes the body put the elements of the part p, which the local c gives the end of the body, on
// their scratch stack, and reports whether it can. With end, p is one element and goes there after the body.
func (w *gatherer) part(p tval.Part, c string, end bool) bool {
	if !slices.Contains(w.a.Vars, c) || w.reads(c) != 1 && p.One {
		return false
	}
	if w.parts == nil {
		w.parts, w.last = map[string]string{}, map[string]int{}
	}
	if x, ok := w.flowOf(c, p.List); ok && !p.One {
		return w.called(p, c, x)
	}
	if w.reads(c) != 1 {
		return false
	}
	at, x := w.assigned(c)
	if at < 0 || len(w.f.Body.Stmts[at].(*code.Set).Dst) != 1 {
		return false
	}
	from := at
	var base string
	if !p.One {
		if from, at, base = w.repetition(x, at); from < 0 {
			return false
		}
	} else if _, ok := x.(*code.Local); !ok {
		return false
	}
	if last, seen := w.last[p.List]; seen && last >= from && !end {
		return false
	}
	w.last[p.List] = at
	w.storage()
	mark, rng := w.local("lm", code.TMark(p.List)), w.local("lr", code.TRange(p.List))
	w.parts[p.Name] = rng
	start := code.Assign(mark, code.CI(tval.OpMark, tval.Type(p.List), code.L(w.scratch)))
	stop := code.Assign(rng, code.C(tval.OpRange, code.L(w.scratch), code.L(mark)))
	if end {
		w.enter(p.List, entry{mark, w.end.at, false})
		w.ends = append(w.ends, start, w.push(p.List, code.L(c)), stop)
		return true
	}
	w.enter(p.List, entry{mark, from, false})
	w.gone = append(w.gone, c)
	if p.One {
		w.instead[at] = []code.Stmt{start, w.push(p.List, x), stop}
		return true
	}
	w.gone = append(w.gone, base)
	w.before[from] = append(w.before[from], start)
	for i := from + 1; i < at; i++ {
		w.elements(w.f.Body.Stmts[i], p.List, mark)
	}
	w.instead[at] = []code.Stmt{stop}
	return true
}

// storage declares the local of the storage of the scratch stacks, once.
func (w *gatherer) storage() {
	if w.scratch == "" {
		w.scratch = w.local("ls", code.THandle(tval.TScratch))
	}
}

// enter records the entry height e of the stack of list, if it is the first.
func (w *gatherer) enter(list string, e entry) {
	if _, ok := w.entry[list]; !ok {
		w.entry[list] = e
		w.types = append(w.types, list)
	}
}

// called makes the local c of the part p hold the range that the calls of the flow x return.
func (w *gatherer) called(p tval.Part, c string, x flow) bool {
	if last, seen := w.last[p.List]; seen && last >= x.first {
		return false
	}
	w.last[p.List] = x.last
	w.storage()
	mark := w.local("lm", code.TMark(p.List))
	first := w.carried(x, c, p.List, mark)
	if p.Whole && (x.null || len(first) > 0) {
		return false // a list that is null is not an empty one
	}
	start := code.Assign(mark, code.CI(tval.OpMark, tval.Type(p.List), code.L(w.scratch)))
	w.before[x.first] = append(append(w.before[x.first], start), first...)
	_, simple := w.f.Body.Stmts[x.call].(*code.If)
	w.enter(p.List, entry{mark, x.first, !simple})
	w.parts[p.Name] = c
	for id, n := range x.rules {
		w.calls[id] += n
	}
	return true
}

func (w *gatherer) push(list string, x code.Expr) code.Stmt {
	return &code.Do{Call: code.CI(tval.OpPush, tval.Type(list), code.L(w.scratch), x)}
}

// repetition returns the statements of the body between which the repetition is matched whose list the
// statement at assigns as x, and the local of the height of the kid stack before its elements, or a
// negative index if its elements are not just those that the statements between push.
func (w *gatherer) repetition(x code.Expr, at int) (int, int, string) {
	if v, ok := x.(*code.Local); ok {
		k, y := w.assigned(v.Name)
		if k < 0 || k >= at || len(w.f.Body.Stmts[k].(*code.Set).Dst) != 1 {
			return -1, 0, ""
		}
		w.gone = append(w.gone, v.Name)
		w.instead[at] = []code.Stmt{}
		at, x = k, y
	}
	c, ok := x.(*code.Call)
	if !ok || c.Callee != prim.OpNewNode || !c.Imm.(prim.Branch).List {
		return -1, 0, ""
	}
	kids, ok := c.Args[1].(*code.Call)
	if !ok || kids.Callee != prim.OpKids {
		return -1, 0, ""
	}
	base, ok := kids.Args[0].(*code.Local)
	if !ok {
		return -1, 0, ""
	}
	from, h := w.assigned(base.Name)
	if hc, ok := h.(*code.Call); !ok || hc.Callee != prim.OpKidsLen || from >= at {
		return -1, 0, ""
	}
	drops := 0
	for _, s := range w.f.Body.Stmts[from+1 : at] {
		code.Walk(&code.Block{Stmts: []code.Stmt{s}}, nil, func(e code.Expr) {
			c, ok := e.(*code.Call)
			if !ok {
				return
			}
			switch c.Callee {
			case prim.OpKidsLen, prim.OpKids, prim.OpSkipKids, prim.OpAppendError:
				ok = false
			case prim.OpDropKids:
				v, is := c.Args[0].(*code.Local)
				ok = is && v.Name == base.Name
				drops++
			}
			if !ok {
				from = -1
			}
		})
	}
	if w.reads(base.Name) != drops+1 {
		return -1, 0, ""
	}
	return from, at, base.Name
}

// elements makes the statement s push the elements that it pushes on the kid stack on the scratch stack of
// list, and cut it to mark where it drops them.
func (w *gatherer) elements(s code.Stmt, list, mark string) {
	code.EachList(&code.Block{Stmts: []code.Stmt{s}}, func(stmts []code.Stmt) []code.Stmt {
		for i, s := range stmts {
			switch c := doneCall(s); {
			case c == nil:
			case c.Callee == prim.OpPushKid:
				stmts[i] = w.push(list, source(stmts[:i], c.Args[0]))
			case c.Callee == prim.OpDropKids:
				stmts[i] = w.cut(mark)
			}
		}
		return stmts
	})
}

func (w *gatherer) cut(mark string) code.Stmt {
	return &code.Do{Call: code.C(tval.OpCut, code.L(w.scratch), code.L(mark))}
}

// source returns the value of which x is a copy after the statements before: that of the local that the
// last of them assigns to x, directly or as the value of a scope that is the value itself
// (prim.OpScopeValue).
func source(before []code.Stmt, x code.Expr) code.Expr {
	for {
		v, ok := x.(*code.Local)
		if !ok {
			return x
		}
		i := len(before) - 1
		var from *code.Local
		for later := map[string]bool{}; i >= 0; i-- {
			set, ok := before[i].(*code.Set)
			if !ok {
				return x
			}
			if len(set.Dst) == 1 && !set.Dst[0].Reg && set.Dst[0].Name == v.Name {
				if from, ok = copied(set.Values[0]).(*code.Local); !ok || later[from.Name] {
					return x
				}
				break
			}
			for _, d := range set.Dst {
				if d.Name == v.Name && !d.Reg {
					return x
				}
				later[d.Name] = true
			}
		}
		if from == nil {
			return x
		}
		x, before = code.L(from.Name), before[:i]
	}
}

// copied returns the value that x gives as it is: the argument of the value of a scope of one element,
// otherwise x.
func copied(x code.Expr) code.Expr {
	if c, ok := x.(*code.Call); ok && isCopy(c) {
		return c.Args[0]
	}
	return x
}

// isCopy reports whether the call c gives its first argument as it is.
func isCopy(c *code.Call) bool {
	s, ok := c.Imm.(prim.Shape)
	return ok && c.Callee == prim.OpScopeValue && !s.Tuple && !s.Elems && s.K == 1 && s.Mode == prim.SinglePass
}

// body returns the statements before the end of the body with the changes of the parts, and with a cut of
// each stack to its entry height before every exit that fails after it.
func (w *gatherer) body() []code.Stmt {
	first := len(w.f.Body.Stmts)
	for _, e := range w.entry {
		first = min(first, e.at)
	}
	var out []code.Stmt
	for i, s := range w.f.Body.Stmts[:w.end.at] {
		if i == first {
			out = append(out, code.Assign(w.scratch, code.C(tval.OpScratch)))
		}
		out = append(out, w.before[i]...)
		b := &code.Block{Stmts: []code.Stmt{s}}
		if in, ok := w.instead[i]; ok {
			b.Stmts = in
		}
		if cuts := w.cuts(i); len(cuts) > 0 {
			code.EachList(b, func(stmts []code.Stmt) []code.Stmt {
				var to []code.Stmt
				for _, s := range stmts {
					if x, ok := s.(*code.Exit); ok && x.Label == w.f.Body.Label {
						to = append(to, w.cuts(i)...)
					}
					to = append(to, s)
				}
				return to
			})
		}
		out = append(out, b.Stmts...)
	}
	if first == w.end.at {
		out = append(out, code.Assign(w.scratch, code.C(tval.OpScratch)))
	}
	return out
}

// cuts returns the cuts of the stacks to their entry heights that a way which leaves the rule at the
// statement i makes.
func (w *gatherer) cuts(i int) []code.Stmt {
	var out []code.Stmt
	for _, t := range w.types {
		if e := w.entry[t]; e.at < i || e.inside && e.at == i {
			out = append(out, w.cut(e.mark))
		}
	}
	return out
}

// dead removes the assignments of variables that nothing reads, if their values have no effect but the
// storage that they take: the values that only the lists of the runtime needed.
func (w *gatherer) dead() {
	for changed := true; changed; {
		changed = false
		read := map[string]bool{}
		for name := range w.late() {
			read[name] = true
		}
		// A read in the one assignment that a local is the place of does not make the local live.
		own := map[code.Expr]bool{}
		code.Walk(w.f.Body, func(s code.Stmt) {
			set, ok := s.(*code.Set)
			if !ok || len(set.Dst) != 1 || set.Dst[0].Reg {
				return
			}
			code.Walk(&code.Block{Stmts: []code.Stmt{set}}, nil, func(e code.Expr) {
				if x, ok := e.(*code.Local); ok && x.Name == set.Dst[0].Name {
					own[e] = true
				}
			})
		}, nil)
		code.Walk(w.f.Body, nil, func(e code.Expr) {
			if x, ok := e.(*code.Local); ok && !own[e] {
				read[x.Name] = true
			}
		})
		unread := func(d code.Place) bool {
			return !d.Reg && d.Name != "" && slices.Contains(w.vars, d.Name) && !read[d.Name]
		}
		code.EachList(w.f.Body, func(stmts []code.Stmt) []code.Stmt {
			out := make([]code.Stmt, 0, len(stmts))
			for _, s := range stmts {
				set, ok := s.(*code.Set)
				if !ok || len(set.Dst) != len(set.Values) {
					out = append(out, s)
					continue
				}
				var dst []code.Place
				var vals []code.Expr
				for i, d := range set.Dst {
					if unread(d) && effectless(set.Values[i]) {
						changed = true
						continue
					}
					dst, vals = append(dst, d), append(vals, set.Values[i])
				}
				if len(dst) > 0 {
					set.Dst, set.Values = dst, vals
					out = append(out, s)
				}
			}
			return out
		})
	}
}

// late returns the locals that the statements read which follow the rewritten body (rewriter.end): those of the
// ranges of the parts, and of the heights to which the stacks are cut at the end.
func (w *gatherer) late() map[string]bool {
	names := map[string]bool{}
	for _, name := range w.parts {
		names[name] = true
	}
	code.Walk(&code.Block{Stmts: w.after}, nil, func(e code.Expr) {
		if x, ok := e.(*code.Local); ok {
			names[x.Name] = true
		}
	})
	return names
}

// effectless reports whether the value e has no effect but the storage that it takes: it counts no unit
// and changes no state that the parse observes.
func effectless(e code.Expr) bool {
	ok := true
	code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: e}}}, nil, func(e code.Expr) {
		switch e := e.(type) {
		case *code.Local, *code.Const, *code.Reg:
		case *code.Binary:
			ok = ok && (e.Op == "+" || e.Op == "-")
		case *code.Call:
			switch e.Callee {
			case prim.OpNewVals, prim.OpAppend, prim.OpNewNode, prim.OpKidsLen, tval.OpMark:
			default:
				ok = ok && isCopy(e)
			}
		default:
			ok = false
		}
	})
	return ok
}

// prune removes the variables that the body does not name.
func (w *gatherer) prune() {
	named := map[string]bool{}
	code.Walk(w.f.Body, func(s code.Stmt) {
		if set, ok := s.(*code.Set); ok {
			for _, d := range set.Dst {
				named[d.Name] = true
			}
		}
	}, func(e code.Expr) {
		if x, ok := e.(*code.Local); ok {
			named[x.Name] = true
		}
	})
	gone := func(name string) bool { return slices.Contains(w.vars, name) && !named[name] }
	w.f.Locals = slices.DeleteFunc(w.f.Locals, func(p code.Param) bool { return gone(p.Name) })
	w.vars = slices.DeleteFunc(w.vars, gone)
}
