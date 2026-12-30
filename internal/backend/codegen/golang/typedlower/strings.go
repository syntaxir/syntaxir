package typedlower

import (
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
	"syntaxir.dev/sxir/internal/ir/core"
)

// The rules of string node types (design record 102, Representation Selection rule 3). A rule of a string node
// type returns the two offsets of its value (tval.offsets) in place of a match cell: of the match of its body, or
// of a capture of the type that its action gives on. A capture of a terminal, a class or an #atomic expression,
// a node of the plain string node type (core.PlainString), keeps the offsets of its match in the same way
// (capturedMatch). On reader input, whose texts are copies that Memory counts, a register holds the match cell in
// place of the offsets, made where they would be, so the texts are copied in the order in which the runtime copies
// them (tval.offsets). A local keeps the offsets only where its one read makes one value: the push of an element of
// a list, whose take makes the node (tval.take), the evaluation of an action that stores the value into a struct,
// which makes it (tval.str), the end of a rule that gives the offsets on, or a copy. Any other local takes the match
// cell of today where it is assigned (tval.box). The memo entry of such a rule holds the match cell of its offsets,
// which a hit hands out, so that every store of a memoized match publishes one node. The functions that may reach a
// commit point of a parse that commits input (record 088), whose text the node needs, keep the value of the runtime, as
// does a parser whose values have no ranges.

// holdsOffsets reports whether the function f may hold the values of string node types as offsets: the parser's
// values have ranges, and no commit point of a parse that commits input (record 088) can drop the text of
// offsets that f holds (commits). It is Representation Selection rule 2, checked per function.
func (l *lowering) holdsOffsets(f *code.Func) bool {
	return !l.spanless && !l.commits(f)
}

// commits reports whether the function f may reach a commit point while it runs: it has a commit site, or it
// calls a rule whose call some commit site lies below (corepass.Commits.Calls). It is the commit sites
// reached while a register of f is live, taken over the whole function.
func (l *lowering) commits(f *code.Func) bool {
	c := l.t.IR.Opts.Commits
	if c == nil || len(c.Sites) == 0 {
		return false
	}
	if l.committed == nil {
		l.committed = map[int]bool{}
		for call := range c.Calls {
			l.committed[call.Rule] = true
		}
	}
	found := false
	code.Walk(f.Body, nil, func(e code.Expr) {
		x, ok := e.(*code.Call)
		if !ok {
			return
		}
		switch x.Callee {
		case prim.OpCommit:
			found = true
		case prim.OpCallRule:
			found = found || l.committed[x.Imm.(prim.RuleCall).Rule]
		}
	})
	return found
}

// stringRule returns the rule of the flat function f, the body of the rule r of the string node type static, as
// a rule that returns the offsets of its value, or nil: the value is the match of the body, or a capture that
// the action passes on.
func (l *lowering) stringRule(r *core.Rule, static *code.StaticType, f *code.Func, a *prim.Attrs) *typedRule {
	if !l.holdsOffsets(f) {
		return nil
	}
	if end, ok := matchEnd(f, a, r.ID); ok {
		return &typedRule{f: f, static: static, end: end}
	}
	end, ok := endOf(converted(f, a, r.ID), a, l.variants)
	if !ok || end.action == nil {
		return nil
	}
	name, ok := passed(end.action)
	if !ok {
		return nil
	}
	act := end.eval.Imm.(prim.Action)
	at := slices.Index(act.Names, name)
	if at < 0 || at+1 >= len(end.eval.Args) {
		return nil
	}
	x, ok := end.eval.Args[at+1].(*code.Local)
	if !ok {
		return nil
	}
	return &typedRule{f: f, static: static, end: ending{at: end.at, eval: end.eval, pass: x.Name}}
}

// converted returns f, or a copy of it without the last statement where that converts the rule's value to its
// node type (runtime.convertResult, not owned): the conversion gives a value of the type as it is, and the end of a
// rule that gives a capture on keeps the offsets only where the capture has the type of the rule (settle).
func converted(f *code.Func, a *prim.Attrs, id int) *code.Func {
	stmts := f.Body.Stmts
	if len(stmts) == 0 {
		return f
	}
	c := assignedCall(stmts[len(stmts)-1], a.Result)
	if c == nil || c.Callee != prim.OpConvertResult {
		return f
	}
	if x := c.Imm.(prim.Conversion); x.Rule != id || x.Owned || len(c.Args) != 1 || !isLocal(c.Args[0], a.Result) {
		return f
	}
	g := *f
	g.Body = &code.Block{Label: f.Body.Label, Stmts: stmts[:len(stmts)-1]}
	return &g
}

// passed returns the capture whose value the typed function f gives as it is, or false if f does anything else.
func passed(f *code.Func) (string, bool) {
	if len(f.Body.Stmts) != 1 {
		return "", false
	}
	set, ok := f.Body.Stmts[0].(*code.Set)
	if !ok || len(set.Values) != 1 {
		return "", false
	}
	c, ok := set.Values[0].(*code.Call)
	if !ok || c.Callee != tval.OpCapture {
		return "", false
	}
	return c.Imm.(tval.Capture).Name, true
}

// matchEnd returns the end of the body of the flat rule f of the ID id whose value is the match of the body,
// with the node type of the rule:
//
//	m = runtime.newMatch(x, runtime.text(x))
//	b = runtime.freshNode(m)
//	v = runtime.scopeValue([one value], m, start)
//	runtime.unfresh(v)
//	v = runtime.convertResult([rule id owned], v, b)
//
// where x is the local that the body's first statements set to the position at its entry, and nothing
// else assigns.
func matchEnd(f *code.Func, a *prim.Attrs, id int) (ending, bool) {
	stmts := f.Body.Stmts
	at := len(stmts) - 5
	if at < 0 {
		return ending{}, false
	}
	m := assignedSet(stmts[at])
	b := assignedSet(stmts[at+1])
	if m == nil || b == nil {
		return ending{}, false
	}
	match, fresh := callOf(m), callOf(b)
	scope, unfresh, conv := assignedCall(stmts[at+2], a.Result), doneCall(stmts[at+3]), assignedCall(stmts[at+4], a.Result)
	if match == nil || match.Callee != prim.OpNewMatch || fresh == nil || fresh.Callee != prim.OpFreshNode ||
		scope == nil || scope.Callee != prim.OpScopeValue || unfresh == nil || unfresh.Callee != prim.OpUnfresh ||
		conv == nil || conv.Callee != prim.OpConvertResult {
		return ending{}, false
	}
	x, ok := match.Args[0].(*code.Local)
	text, isCall := match.Args[1].(*code.Call)
	if !ok || !isCall || text.Callee != prim.OpText || !isLocal(text.Args[0], x.Name) {
		return ending{}, false
	}
	shape := scope.Imm.(prim.Shape)
	if shape.Tuple || shape.Elems || shape.K != 1 || shape.Mode != prim.SinglePass || !isLocal(scope.Args[0], m.Dst[0].Name) {
		return ending{}, false
	}
	if !isLocal(fresh.Args[0], m.Dst[0].Name) || !isLocal(unfresh.Args[0], a.Result) {
		return ending{}, false
	}
	if c := conv.Imm.(prim.Conversion); c.Rule != id || !c.Owned || !isLocal(conv.Args[0], a.Result) || !isLocal(conv.Args[1], b.Dst[0].Name) {
		return ending{}, false
	}
	if !entered(f, x.Name, at) {
		return ending{}, false
	}
	return ending{at: at, match: x.Name}, true
}

// capturedMatch returns the offsets (tval.offsets) of the match of the capture s, or nil: s assigns to one local
// the match of a terminal, a class or an #atomic expression, whose text is the input from the position at which
// it began, as runtime.text reads it or as a literal that matched it unit by unit, whose text the offsets keep:
//
//	v = runtime.newMatch(x, runtime.text(x))
//	v = runtime.newMatch(x, runtime.str["a"])
//
// A literal with U+FFFD gives runtime.literalText, which capturedMatch does not accept: its node keeps the dynamic
// form, since runtime.LiteralText returns the literal's text, and reads the input only in the bytes unit when the
// match is not as long as the literal. This function names no reason beyond that; the costs of the two forms are
// not measured (see record 229).
func capturedMatch(s *code.Set) *code.Call {
	if len(s.Dst) != 1 || s.Dst[0].Reg || len(s.Values) != 1 {
		return nil
	}
	c, ok := s.Values[0].(*code.Call)
	if !ok || c.Callee != prim.OpNewMatch || len(c.Args) != 2 {
		return nil
	}
	x, ok := c.Args[0].(*code.Local)
	if !ok {
		return nil
	}
	imm := tval.Offsets{Type: core.PlainString}
	text, ok := c.Args[1].(*code.Call)
	switch {
	case ok && text.Callee == prim.OpText && len(text.Args) == 1 && isLocal(text.Args[0], x.Name):
	case ok && text.Callee == prim.OpStr:
		imm.Literal, imm.Text = true, string(text.Imm.(prim.Chars))
	default:
		return nil
	}
	return code.CI(tval.OpOffsets, imm, x, code.R(prim.Pos))
}

// assignedSet returns the assignment s of the value of one call to one local, or nil.
func assignedSet(s code.Stmt) *code.Set {
	set, ok := s.(*code.Set)
	if !ok || len(set.Dst) != 1 || len(set.Values) != 1 || set.Dst[0].Reg {
		return nil
	}
	if _, ok := set.Values[0].(*code.Call); !ok {
		return nil
	}
	return set
}

// callOf returns the call that the assignment s assigns.
func callOf(s *code.Set) *code.Call { return s.Values[0].(*code.Call) }

// isLocal reports whether e reads the local name.
func isLocal(e code.Expr, name string) bool {
	x, ok := e.(*code.Local)
	return ok && x.Name == name
}

// entered reports whether one of the statements of the body of f before at sets the local name to the
// position, and no other statement of f assigns it: the local holds the position at which the body was
// entered wherever the body reaches at.
func entered(f *code.Func, name string, at int) bool {
	set := 0
	code.Walk(f.Body, func(s code.Stmt) {
		if st, ok := s.(*code.Set); ok {
			for _, d := range st.Dst {
				if !d.Reg && d.Name == name {
					set++
				}
			}
		}
	}, nil)
	if set != 1 {
		return false
	}
	for _, s := range f.Body.Stmts[:at] {
		if st, ok := s.(*code.Set); ok && len(st.Dst) == 1 && !st.Dst[0].Reg && st.Dst[0].Name == name && len(st.Values) == 1 {
			r, ok := st.Values[0].(*code.Reg)
			return ok && r.Name == prim.Pos
		}
	}
	return false
}

// strEnd rewrites the end of the body of the rule r, which returns the offsets of its match.
func (w *rewriter) strEnd(r *typedRule) {
	stmts := w.f.Body.Stmts[:r.end.at:r.end.at]
	end := code.CI(tval.OpOffsets, tval.Offsets{Type: r.static.Name}, code.L(r.end.match), code.R(prim.Pos))
	w.f.Body.Stmts = append(stmts, code.Assign(w.a.Result, end))
}

// storedOnce reports whether the function f, whose typed rule is r or nil, reads the local name of the string
// node type typ once, in a statement that makes one value of it each time it runs: the push of an element of a
// list of typ, which keeps the offsets until the list is taken; the evaluation of the action at the end of r, which
// makes the node that the action stores into a struct or gives the offsets on; the end of r that gives them on; or a
// copy to another local. The read must also run no more often than the local is assigned: no loop holds it that does
// not hold every assignment of the local. Any other local holds the value of the runtime, made where it is assigned.
func (l *lowering) storedOnce(f *code.Func, r *typedRule, name, typ string) bool {
	reads, stored := 0, false
	code.Walk(f.Body, func(s code.Stmt) {
		switch s := s.(type) {
		case *code.Do:
			if s.Call.Callee == tval.OpPush && isLocal(s.Call.Args[1], name) {
				stored = l.m.Static(string(s.Call.Imm.(tval.Type))).Elem == code.TStatic(typ)
			}
		case *code.Set:
			if !readsLocal(s, name) || len(s.Values) != 1 {
				return
			}
			c, isCall := s.Values[0].(*code.Call)
			switch {
			case len(s.Dst) == 1 && !s.Dst[0].Reg && isLocal(s.Values[0], name):
				stored = true
			case isCall && r != nil && r.end.pass == name:
				stored = true
			case isCall && r != nil && c == r.end.eval:
				stored = endReads(r, c, name) == typ
			}
		}
	}, func(e code.Expr) {
		if isLocal(e, name) {
			reads++
		}
	})
	return reads == 1 && stored && !inLoopAlone(f.Body, name)
}

// readsLocal reports whether the statement s, an assignment, reads the local name.
func readsLocal(s *code.Set, name string) bool {
	found := false
	code.Walk(&code.Block{Stmts: []code.Stmt{s}}, nil, func(e code.Expr) {
		found = found || isLocal(e, name)
	})
	return found
}

// endReads returns the static type in which the typed function of the action at the end of r reads the
// argument name of its evaluation c, or "".
func endReads(r *typedRule, c *code.Call, name string) string {
	if r.end.action == nil {
		return ""
	}
	act := c.Imm.(prim.Action)
	for i, x := range c.Args[1:] {
		if isLocal(x, name) && i < len(act.Names) {
			return tval.Captures(r.end.action)[act.Names[i]]
		}
	}
	return ""
}

// inLoopAlone reports whether a loop of b holds a read of the local name but not every assignment of it.
func inLoopAlone(b *code.Block, name string) bool {
	found := false
	var visit func(b *code.Block)
	visit = func(b *code.Block) {
		code.Walk(b, func(s code.Stmt) {
			lp, ok := s.(*code.Loop)
			if !ok || found {
				return
			}
			reads, sets := 0, 0
			code.Walk(lp.Body, func(s code.Stmt) {
				if st, ok := s.(*code.Set); ok {
					for _, d := range st.Dst {
						if !d.Reg && d.Name == name {
							sets++
						}
					}
				}
			}, func(e code.Expr) {
				if isLocal(e, name) {
					reads++
				}
			})
			if reads > 0 && sets < assignments(b, name) {
				found = true
			}
		}, nil)
	}
	visit(b)
	return found
}

// assignments returns the number of the statements of b that assign the local name.
func assignments(b *code.Block, name string) int {
	n := 0
	code.Walk(b, func(s code.Stmt) {
		if st, ok := s.(*code.Set); ok {
			for _, d := range st.Dst {
				if !d.Reg && d.Name == name {
					n++
				}
			}
		}
	}, nil)
	return n
}

// nodeBoxes returns the joins of string node types whose values the functions of m box (tval.box): a join may hold
// a published string node, which the runtime does not read.
func nodeBoxes(m *code.Module) map[string]bool {
	out := map[string]bool{}
	for _, f := range m.Funcs {
		code.Walk(f.Body, nil, func(e code.Expr) {
			c, ok := e.(*code.Call)
			if !ok || c.Callee != tval.OpBox {
				return
			}
			var t string
			switch x := c.Args[0].(type) {
			case *code.Local:
				if i := slices.IndexFunc(f.Locals, func(p code.Param) bool { return p.Name == x.Name }); i >= 0 && (f.Locals[i].Type.Kind == code.KStatic || f.Locals[i].Type.Kind == code.KStr) {
					t = f.Locals[i].Type.Handle
				}
			case *code.Call:
				if x.Callee == tval.OpUp || x.Callee == tval.OpUnbox {
					t = string(x.Imm.(tval.Type))
				}
			}
			if s := m.Static(t); s != nil && m.HoldsString(s) {
				out[t] = true
			}
		})
	}
	return out
}
