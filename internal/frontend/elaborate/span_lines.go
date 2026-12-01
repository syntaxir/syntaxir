package elaborate

import (
	"syntaxir.dev/sxir/internal/frontend/astinspect"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// spanValued reports whether the operator line with the expression e is span-valued (design record
// 087, Mechanism A): the value of its operator is one string node of exactly its match, whose text is
// the input of the match's range, so that it is a function of the start and end of the match. That
// holds for a literal (also case-insensitive), a character class, ".", a choice of those, and an
// #atomic expression, with no capture in the line. A line that can insert a token is not
// span-valued: it contains a #missing literal, or an #atomic of it calls a rule that can reach one
// (Rule.Missing), since the value of an inserted literal is not the input of its range. Such a line
// matches the same input with the same events whether or not it builds its value: its only calls
// are inside #atomic, which evaluates them without values in either case.
func (b *coreBuilder) spanValued(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Literal, *ast.CharClass, *ast.Any:
		return true
	case *ast.Group:
		return b.spanValued(e.Expr)
	case *ast.Choice:
		for _, a := range e.Alts {
			if !b.spanValued(a) {
				return false
			}
		}
		return len(e.Alts) > 0
	case *ast.Attributed:
		// #ignorecase has set IgnoreCase on the literals of its expression and changes no value.
		for _, a := range e.Attrs {
			if !a.Pragma || a.Name != "ignorecase" {
				return false
			}
		}
		return b.spanValued(e.Expr)
	case *ast.Atomic:
		return !b.mayInsert(e.Expr) && !hasCapture(e.Expr)
	}
	return false
}

// mayInsert reports whether e contains a #missing literal or calls a rule that can reach one.
func (b *coreBuilder) mayInsert(e ast.Expr) bool {
	found := false
	astinspect.WalkExpr(e, func(x ast.Expr) {
		switch x := x.(type) {
		case *ast.Attributed:
			for _, a := range x.Attrs {
				if a.Name == "missing" {
					found = true
				}
			}
		case *ast.Ref:
			if r := b.in.ByName[x.Name]; r == nil || r.Missing {
				found = true
			}
		}
	})
	return found
}

// hasCapture reports whether e contains a capture, which gives the line a capture slot.
func hasCapture(e ast.Expr) bool {
	found := false
	astinspect.WalkExpr(e, func(x ast.Expr) {
		if _, ok := x.(*ast.Capture); ok {
			found = true
		}
	})
	return found
}

// readsLocal reports whether the action expression t reads the local of kind k.
func readsLocal(t core.ActionExpr, k core.LocalKind) bool {
	found := false
	core.WalkActionExpr(t, func(x core.ActionExpr) {
		if l, ok := x.(*core.Local); ok && l.Kind == k {
			found = true
		}
	})
	return found
}
