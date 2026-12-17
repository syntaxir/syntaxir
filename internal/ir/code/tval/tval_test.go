package tval

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
)

// testModule returns an Action module with the structs A { X dyn } and B { A A }, the join J = A | B, and the
// function f whose body is body.
func testModule(body func(b *code.Builder)) *code.Module {
	m := code.NewModule("typed")
	m.AddComponent("host", "The values of the runtime.")
	dyn := m.AddHandle("Val", "host", "A value.")
	m.AddComponent("seq", "Lists.")
	m.AddHandle(action.Seq, "seq", "Elements.")
	m.Statics = []*code.StaticType{
		{Name: "A", Fields: []code.Param{code.P("X", dyn)}},
		{Name: "B", Fields: []code.Param{code.P("A", code.TStatic("A"))}},
		{Name: "J", Members: []string{"A", "B"}},
	}
	Declare(m, "Val", "")
	m.AddFunc("f", []code.Param{code.P("x", dyn), code.P("e", code.THandle(action.Seq))}, nil, nil, body)
	return m
}

func newOf(typ string, elems uint64) New {
	return New{action.New{Type: typ, Elems: elems}}
}

// TestTyping checks that the verifier takes the uses of the operations that their contracts allow and rejects the
// others.
func TestTyping(t *testing.T) {
	a := func() code.Expr { return code.CI(OpNew, newOf("A", 0), code.L("x")) }
	for _, c := range []struct {
		name string
		x    func() code.Expr
		want string
	}{
		{"struct", a, ""},
		{"nested", func() code.Expr { return code.CI(OpNew, newOf("B", 0), a()) }, ""},
		{"elements", func() code.Expr { return code.CI(OpNew, newOf("A", 1), code.L("e")) }, ""},
		{"up", func() code.Expr { return code.CI(OpUp, Type("J"), a()) }, ""},
		{"box", func() code.Expr { return code.C(OpBox, a()) }, ""},
		{"capture", func() code.Expr { return code.CI(OpNew, newOf("B", 0), code.CI(OpCapture, Capture{"a", "A"})) }, ""},
		{"field count", func() code.Expr { return code.CI(OpNew, newOf("A", 0)) }, "0 fields of A, which declares 1"},
		{"undeclared struct", func() code.Expr { return code.CI(OpNew, newOf("C", 0)) }, "C is not a struct type of the module"},
		{"struct of a join", func() code.Expr { return code.CI(OpNew, newOf("J", 0)) }, "J is not a struct type of the module"},
		{"static value in a field of the runtime", func() code.Expr { return code.CI(OpNew, newOf("A", 0), a()) }, "field X of A"},
		{"field of another struct", func() code.Expr {
			return code.CI(OpNew, newOf("B", 0), code.CI(OpNew, newOf("B", 0), code.L("x")))
		}, "field A of B"},
		{"value for elements", func() code.Expr { return code.CI(OpNew, newOf("A", 1), code.L("x")) }, "not the elements of a list"},
		{"up to a struct", func() code.Expr { return code.CI(OpUp, Type("A"), a()) }, "A is not a join of the module"},
		{"up of a value of the runtime", func() code.Expr { return code.CI(OpUp, Type("J"), code.L("x")) }, "not of a static type"},
		{"box of a value of the runtime", func() code.Expr { return code.C(OpBox, code.L("x")) }, "not of a static type"},
		{"undeclared capture type", func() code.Expr { return code.CI(OpCapture, Capture{"a", "C"}) }, `undeclared static type "C"`},
	} {
		err := code.Verify(testModule(func(b *code.Builder) { b.Let("v", c.x()) }))
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want an error with %q", c.name, err, c.want)
		}
	}
}

// TestFacts checks what the lowering reads of a typed function: whether it reads the context, whether it makes a
// struct, and the captures that it reads typed.
func TestFacts(t *testing.T) {
	m := testModule(func(b *code.Builder) {
		b.Let("v", code.CI(OpNew, newOf("B", 0), code.CI(OpCapture, Capture{"a", "A"})))
	})
	if f := m.Funcs[0]; ReadsContext(f) || !Makes(f) || Captures(f)["a"] != "A" {
		t.Errorf("a constructor over a capture: context %v, makes %v, captures %v", ReadsContext(f), Makes(f), Captures(f))
	}
	m = testModule(func(b *code.Builder) { b.Let("v", code.CI(OpCapture, Capture{"a", "A"})) })
	if f := m.Funcs[0]; ReadsContext(f) || Makes(f) {
		t.Errorf("a capture passed on: context %v, makes %v", ReadsContext(f), Makes(f))
	}
	m = testModule(func(b *code.Builder) { b.Do("action.dropKids") })
	if !ReadsContext(m.Funcs[0]) {
		t.Errorf("an operation of the kid stack reads no context")
	}
}
