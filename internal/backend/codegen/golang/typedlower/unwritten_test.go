package typedlower

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
)

// TestFailedCallAssignsNull checks that a typed call into a place of the runtime assigns null to the place where it
// fails if a read reaches that value, as the call of the runtime does, and adds nothing where no read does.
func TestFailedCallAssignsNull(t *testing.T) {
	for _, read := range []bool{false, true} {
		m := code.NewModule("m")
		m.Statics = []*code.StaticType{{Name: "A"}}
		f := m.AddFunc("f", nil, nil, nil, func(b *code.Builder) {
			b.Append(&code.If{
				Init: &code.Set{Dst: []code.Place{{Name: "x"}, {Name: "ok"}}, Values: []code.Expr{code.CI(prim.OpCallRule, prim.RuleCall{Rule: 1})}},
				Cond: code.Not(code.L("ok")), Then: &code.Block{Stmts: code.Stmts(&code.Func{}, func(b *code.Builder) { b.Exit("fail") })}})
		})
		w := &rewriter{l: &lowering{m: m, typed: map[int]*typedRule{1: {static: m.Statics[0]}}}, f: f, a: &prim.Attrs{},
			types: map[string]string{}, typed: map[*code.Local]bool{}, unwritten: map[string]bool{"x": read}}
		out := w.list(f.Body.Stmts)
		if len(out) != 2 {
			t.Fatalf("%d statements, want the call and the assignment of its boxed value", len(out))
		}
		if v := assignedCall(out[1], "x"); v == nil || v.Callee != tval.OpBox {
			t.Errorf("the statement after the call does not box its value into the place")
		}
		then := out[0].(*code.If).Then.Stmts
		v := assignedValue(then[0], "x")
		if got := v != nil && isNull(v); got != read || len(then) > 2 {
			t.Errorf("a read reaches the failure: %v; null is assigned there: %v", read, got)
		}
		if !strings.HasPrefix(out[0].(*code.If).Init.Dst[0].Name, "t") {
			t.Errorf("the call assigns %s, not a register of its own", out[0].(*code.If).Init.Dst[0].Name)
		}
	}
}
