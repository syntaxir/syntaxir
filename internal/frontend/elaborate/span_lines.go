package elaborate

import (
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// spanValued reports whether the operator line with the expression e is span-valued (design record
// 087, Mechanism A; check.SpanValued): the value of its operator is one string node of exactly its
// match, whose text is the input of the match's range, so that it is a function of the start and end
// of the match, and the line has no capture. A line that can insert a token is not span-valued: it
// contains a #missing literal, or an #atomic of it calls a rule that can reach one (Rule.Missing).
func (b *coreBuilder) spanValued(e ast.Expr) bool {
	return check.SpanValued(e, func(name string) bool {
		r := b.in.ByName[name]
		return r == nil || r.Missing
	})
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
