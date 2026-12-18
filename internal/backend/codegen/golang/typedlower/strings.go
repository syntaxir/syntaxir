package typedlower

import (
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
	"syntaxir.dev/sxir/internal/ir/core"
)

// The rules of string node types (design record 102, Representation Selection rule 3). A rule whose value is
// the match of its body, of a named node type whose value is a string, returns the two offsets of the match
// (tval.offsets) in place of a match cell. A local of its caller keeps the offsets only where its one read
// pushes the value on the scratch stack of a list, which makes the node (tval.str); any other local takes the
// match cell of today where it is assigned (tval.box). A rule that an ordinary parse memoizes keeps the value
// of the runtime, as do the rules of a table whose parses commit input (record 088) and those of a parser
// whose values have no ranges.

// stringNode returns the named node type of string value, without captures, that the rule r has, or false.
func stringNode(r *core.Rule) (types.NodeTy, bool) {
	n, ok := r.Type.(types.NodeTy)
	return n, ok && n.Name != "" && n.Value == types.TyString && len(n.Caps) == 0
}

// holdsOffsets reports whether the table may hold the values of string node types as offsets.
func (l *lowering) holdsOffsets() bool {
	c := l.t.IR.Opts.Commits
	return !l.spanless && (c == nil || len(c.Sites) == 0)
}

// stringRule returns the rule of the flat function f, the body of the rule r, as a rule that returns the
// offsets of its match, or nil.
func (l *lowering) stringRule(r *core.Rule, f *code.Func, a *prim.Attrs) *typedRule {
	n, ok := stringNode(r)
	if !ok || r.Policy.Memo && !r.Policy.Plain || !l.holdsOffsets() {
		return nil
	}
	end, ok := matchEnd(f, a, r.ID)
	if !ok {
		return nil
	}
	return &typedRule{f: f, static: &code.StaticType{Name: n.Name, String: true, Source: n}, end: end}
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

// declareStrings adds to the module the string node types of the rules that return offsets, and makes them
// the elements of the list types whose elements have them.
func (l *lowering) declareStrings() {
	for _, r := range l.typed {
		if !r.static.String {
			continue
		}
		if s := l.m.Static(r.static.Name); s != nil {
			r.static = s
			continue
		}
		l.m.Statics = append(l.m.Statics, r.static)
		for i, s := range l.m.Statics {
			src, ok := s.Source.(types.ListTy)
			if !ok || s.Elem.Kind != code.KHandle {
				continue
			}
			if n, ok := src.Elem.(types.NodeTy); ok && n.Name == r.static.Name {
				x := *s
				x.Elem = code.TStatic(r.static.Name)
				l.m.Statics[i] = &x
			}
		}
	}
}

// strEnd rewrites the end of the body of the rule r, which returns the offsets of its match.
func (w *rewriter) strEnd(r *typedRule) {
	stmts := w.f.Body.Stmts[:r.end.at:r.end.at]
	end := code.CI(tval.OpOffsets, tval.Type(r.static.Name), code.L(r.end.match), code.R(prim.Pos))
	w.f.Body.Stmts = append(stmts, code.Assign(w.a.Result, end))
}

// storedOnce reports whether the function f reads the local name once, as the element that a push on the
// scratch stack of a list of the string node type typ stores. Copies to other locals are reads too.
func (l *lowering) storedOnce(f *code.Func, name, typ string) bool {
	reads, stored := 0, false
	code.Walk(f.Body, func(s code.Stmt) {
		d, ok := s.(*code.Do)
		if !ok || d.Call.Callee != tval.OpPush || !isLocal(d.Call.Args[1], name) {
			return
		}
		elem := l.m.Static(string(d.Call.Imm.(tval.Type))).Elem
		stored = elem == code.TStatic(typ)
	}, func(e code.Expr) {
		if isLocal(e, name) {
			reads++
		}
	})
	return reads == 1 && stored
}
