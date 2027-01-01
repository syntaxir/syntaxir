package tval

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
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
		{Name: "S", String: true},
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
		{"node of a string node type", func() code.Expr { return code.CI(OpNew, newOf("S", 0)) }, "S is not a struct type of the module"},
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

// testExec returns an Exec module with the statics of testModule, the operations of the runtime that Declare and
// CallRule build on, a function for each of rules whose result r has the type given, and a caller g whose body is
// body, with the parameters x, a value of the runtime, and a and b of the types A and B.
func testExec(rules map[string]code.Type, body func(b *code.Builder)) *code.Module {
	m := code.NewModule("exec")
	m.AddComponent("host", "The values of the runtime.")
	dyn, ctx := m.AddHandle(prim.TValue, "host", "A value."), m.AddHandle(prim.TCtx, "host", "A context.")
	m.Statics = []*code.StaticType{
		{Name: "A", Fields: []code.Param{code.P("X", dyn)}},
		{Name: "B", Fields: []code.Param{code.P("A", code.TStatic("A"))}},
		{Name: "J", Members: []string{"A", "B"}},
		{Name: "K", Members: []string{"A", "S"}, Held: true},
		{Name: "L", Members: []string{"A", "S"}},
		{Name: "S", String: true},
		{Name: "[]A", Elem: code.TStatic("A")},
		{Name: "[]S", Elem: code.TStatic("S")},
	}
	m.AddOp(&code.Op{Name: prim.OpEval, Component: "host", Params: []code.Param{code.P("c", ctx)}, Results: []code.Type{dyn}, Contract: "Evaluates an action."})
	m.AddOp(CallRule(&code.Op{Name: prim.OpCallRule, Component: "host", Results: []code.Type{dyn, code.TBool}, ImmType: reflect.TypeFor[prim.RuleCall](), Imm: "the rule", Contract: "Calls a rule."}))
	Declare(m, prim.TValue, prim.TCtx)
	for _, name := range slices.Sorted(maps.Keys(rules)) {
		f := m.AddFunc(name, nil, nil, nil, func(b *code.Builder) { b.Var("r", rules[name]) })
		f.Attrs = &prim.Attrs{Result: "r"}
	}
	m.AddFunc("g", []code.Param{code.P("c", ctx), code.P("x", dyn), code.P("a", code.TStatic("A")), code.P("b", code.TStatic("B"))}, nil, nil, body)
	return m
}

func evalOf(action int, typ string, names, captures []string) Eval {
	return Eval{prim.Action{Action: action, Capture: prim.Capture{Names: names}}, typ, captures, nil}
}

// TestExecTyping checks the typing rules of the operations of the Exec module: eval takes each capture in the type
// that its signature gives it and gives the type that it names, unbox takes a value of the runtime, and a call of a
// rule gives the static type that it names.
func TestExecTyping(t *testing.T) {
	eval := func(e Eval, caps ...code.Expr) func(*code.Builder) {
		return func(b *code.Builder) {
			b.Let("v", code.CI(OpEval, e, append([]code.Expr{code.L("c"), code.Int(0)}, caps...)...))
		}
	}
	names := []string{"p", "q"}
	offsets := code.CI(OpOffsets, Offsets{Type: "S"}, code.Int(0), code.Int(1))
	push := func(elem string, x code.Expr) func(*code.Builder) {
		return func(b *code.Builder) {
			b.Append(&code.Do{Call: code.CI(OpPush, Type("[]"+elem), code.C(OpScratch), x)})
		}
	}
	call := func(static string, to func(b *code.Builder)) func(*code.Builder) {
		return func(b *code.Builder) {
			b.LetN([]string{"v", "ok"}, code.CI(prim.OpCallRule, prim.RuleCall{Rule: 0, Static: static}))
			to(b)
		}
	}
	for _, c := range []struct {
		name string
		body func(b *code.Builder)
		want string
	}{
		{"eval", eval(evalOf(1, "B", names, []string{"A", ""}), code.L("a"), code.L("x")), ""},
		{"eval with a static capture for a value", eval(evalOf(1, "B", names, []string{"", ""}), code.L("a"), code.L("x")), "capture p"},
		{"eval with a value for a static capture", eval(evalOf(1, "B", names, []string{"A", "A"}), code.L("a"), code.L("x")), "capture q"},
		{"eval with a capture of another static type", eval(evalOf(1, "B", names, []string{"A", ""}), code.L("b"), code.L("x")), "capture p"},
		{"eval with a capture missing", eval(evalOf(1, "B", names, []string{"A", ""}), code.L("a")), "1 captures"},
		{"eval with a capture type missing", eval(evalOf(1, "B", names, []string{"A"}), code.L("a"), code.L("x")), "1 capture types"},
		{"eval of an undeclared type", eval(evalOf(1, "C", nil, nil)), `undeclared static type "C"`},
		{"eval boxed as its type", func(b *code.Builder) {
			b.Let("v", code.C(OpBox, code.CI(OpEval, evalOf(1, "A", nil, nil), code.L("c"), code.Int(0))))
		}, ""},
		{"unbox", func(b *code.Builder) { b.Let("v", code.CI(OpUp, Type("J"), code.CI(OpUnbox, Type("A"), code.L("x")))) }, ""},
		{"unbox of a static value", func(b *code.Builder) { b.Let("v", code.CI(OpUnbox, Type("A"), code.L("a"))) }, "type A"},
		{"unbox to an undeclared type", func(b *code.Builder) { b.Let("v", code.CI(OpUnbox, Type("C"), code.L("x"))) }, `undeclared static type "C"`},
		{"rule call of a static type", call("A", func(b *code.Builder) { b.Let("w", code.C(OpBox, code.L("v"))) }), ""},
		{"rule call of an undeclared type", call("C", func(*code.Builder) {}), `undeclared static type "C"`},
		{"rule call of a value, boxed", call("", func(b *code.Builder) { b.Let("w", code.C(OpBox, code.L("v"))) }), "not of a static type"},
		{"offsets, made a node and boxed", func(b *code.Builder) {
			b.Let("o", code.CI(OpOffsets, Offsets{Type: "S"}, code.Int(0), code.Int(1)))
			b.Let("n", code.C(OpStr, code.L("o")))
			b.Let("w", code.C(OpBox, code.L("o")))
			b.Let("u", code.CI(OpUp, Type("K"), code.L("n")))
		}, ""},
		{"node boxed", func(b *code.Builder) {
			b.Let("n", code.C(OpStr, code.CI(OpOffsets, Offsets{Type: "S"}, code.Int(0), code.Int(1))))
			b.Let("u", code.C(OpBox, code.L("n")))
		}, "S may hold a published string node"},
		{"join of a node boxed", func(b *code.Builder) {
			b.Let("n", code.CI(OpUp, Type("K"), code.C(OpStr, code.CI(OpOffsets, Offsets{Type: "S"}, code.Int(0), code.Int(1)))))
			b.Let("u", code.C(OpBox, code.L("n")))
		}, "K may hold a published string node"},
		{"offsets of a literal", func(b *code.Builder) {
			b.Let("n", code.C(OpStr, code.CI(OpOffsets, Offsets{Type: "S", Literal: true, Text: "a"}, code.Int(0), code.Int(1))))
		}, ""},
		{"offsets of a struct type", func(b *code.Builder) { b.Let("o", code.CI(OpOffsets, Offsets{Type: "A"}, code.Int(0), code.Int(1))) }, "A is not a string node type"},
		{"offsets of an int", func(b *code.Builder) {
			b.Let("o", code.CI(OpOffsets, Offsets{Type: "S"}, code.BoolC(true), code.Int(1)))
		}, "bool"},
		{"node of a static value", func(b *code.Builder) { b.Let("n", code.C(OpStr, code.L("a"))) }, "not one held in the offsets form"},
		{"rule call of a string node type", call("S", func(b *code.Builder) { b.Let("n", code.C(OpStr, code.L("v"))) }), ""},
		{"rule call of a string node type, read as a node", call("S", func(b *code.Builder) { b.Let("n", code.CI(OpUp, Type("J"), code.L("v"))) }), "the join J does not hold S"},
		{"offsets of a struct type in a local", func(b *code.Builder) { b.Var("o", code.TStr("A")) }, "not a declared string node type"},
		{"offsets of a join without string node types in a local", func(b *code.Builder) { b.Var("o", code.TStr("J")) }, "not a declared string node type"},
		{"offsets held in a join, made its value", call("S", func(b *code.Builder) {
			b.Var("k", code.TStr("K"))
			b.Set("k", code.CI(OpUp, Type("K"), code.L("v")))
			b.Set("k", code.C(OpHold, code.CI(OpUp, Type("K"), code.L("a"))))
			b.Let("n", code.C(OpStr, code.L("k")))
			b.Let("u", code.CI(OpUp, Type("K"), code.L("n")))
		}), ""},
		{"eval of a held join, held", func(b *code.Builder) {
			b.Var("k", code.TStr("K"))
			b.Set("k", code.C(OpHold, code.CI(OpEval, evalOf(1, "K", nil, nil), code.L("c"), code.Int(0))))
		}, ""},
		{"eval of a held join in a register of the join", func(b *code.Builder) {
			b.Var("k", code.TStr("K"))
			b.Set("k", code.CI(OpEval, evalOf(1, "K", nil, nil), code.L("c"), code.Int(0)))
		}, "K"},
		{"offsets pushed on the stack of a list of string nodes", push("S", offsets), ""},
		{"value of the runtime pushed on the stack of a list of string nodes", push("S", code.L("x")), ""},
		{"node pushed on the stack of a list of string nodes", push("S", code.C(OpStr, offsets)), "an element of type"},
		{"struct pushed on the stack of a list of structs", push("A", code.L("a")), ""},
		{"offsets pushed on the stack of a list of structs", push("A", offsets), "an element of type"},
		{"eval of a string node type, made a node", func(b *code.Builder) {
			b.Let("n", code.C(OpStr, code.CI(OpEval, evalOf(1, "S", nil, nil), code.L("c"), code.Int(0))))
		}, ""},
		{"struct value held in a join of the offsets form", func(b *code.Builder) { b.Let("k", code.C(OpHold, code.L("a"))) }, "not a held join"},
		{"offsets of a join that is not held in a local", func(b *code.Builder) { b.Var("o", code.TStr("L")) }, "not a declared string node type or a held join"},
		{"struct value held in a join that is not held", func(b *code.Builder) {
			b.Let("l", code.C(OpHold, code.CI(OpUp, Type("L"), code.L("a"))))
		}, "L is not a held join"},
		{"offsets put into a join that is not held", call("S", func(b *code.Builder) { b.Let("l", code.CI(OpUp, Type("L"), code.L("v"))) }), "not a declared string node type or a held join"},
		{"join of the offsets form boxed", call("S", func(b *code.Builder) {
			b.Let("w", code.C(OpBox, code.CI(OpUp, Type("K"), code.L("v"))))
		}), "K may hold a published string node"},
	} {
		err := code.Verify(testExec(nil, c.body))
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want an error with %q", c.name, err, c.want)
		}
	}
}

// TestCheckCalls checks that a call of a typed action whose signature is not that of its function, and a call of a
// rule whose static type is not that of the rule's result, are rejected.
func TestCheckCalls(t *testing.T) {
	// The action 1 makes a B of the capture p, an A, and the action 2 has no typed function.
	actions := testModule(func(b *code.Builder) {
		b.Let("v", code.CI(OpNew, newOf("B", 0), code.CI(OpCapture, Capture{"p", "A"})))
	})
	actions.Funcs[0].Attrs = &action.Site{Site: 1, Result: "v", Static: "B", Typed: true}
	names := []string{"p", "q"}
	for _, c := range []struct {
		name string
		imm  any
		want string
	}{
		{"eval", evalOf(1, "B", names, []string{"A", ""}), ""},
		{"eval of another result", evalOf(1, "A", names, []string{"A", ""}), "gives a value of B, not a value of A"},
		{"eval with a capture boxed", evalOf(1, "B", names, []string{"", ""}), "reads the capture p as a value of A"},
		{"eval with a capture of another type", evalOf(1, "B", names, []string{"B", ""}), "reads the capture p as a value of A"},
		{"eval with a static capture that is read as a value", evalOf(1, "B", names, []string{"A", "A"}), "reads the capture q as a value of the runtime"},
		{"eval of an action without a typed function", evalOf(2, "B", nil, nil), "no typed function"},
		{"rule of its type", prim.RuleCall{Rule: 0, Static: "A"}, ""},
		{"rule of another type", prim.RuleCall{Rule: 0, Static: "B"}, "gives a value of A, not a value of B"},
		{"static rule called for a value", prim.RuleCall{Rule: 0}, "gives a value of A, not a value of the runtime"},
		{"rule of values", prim.RuleCall{Rule: 1}, ""},
		{"rule of values called for a static type", prim.RuleCall{Rule: 1, Static: "A"}, "gives a value of the runtime, not a value of A"},
		{"rule of offsets", prim.RuleCall{Rule: 2, Static: "S"}, ""},
		{"rule that gives a node where the call takes offsets", prim.RuleCall{Rule: 3, Static: "S"}, "gives its value in the form S, not"},
		{"rule that gives a list where the call takes a range", prim.RuleCall{Rule: 4, Static: "[]A"}, "gives its value in the form []A, not"},
		{"rule that gives offsets of a join that is not held", prim.RuleCall{Rule: 5, Static: "L"}, "gives its value in the form"},
		{"rule without a function", prim.RuleCall{Rule: 6, Static: "A"}, "gives a value of the runtime, not a value of A"},
	} {
		m := testExec(map[string]code.Type{"r0": code.TStatic("A"), "r1": code.THandle(prim.TValue),
			"r2": code.TStr("S"), "r3": code.TStatic("S"), "r4": code.TStatic("[]A"), "r5": code.TStr("L")}, func(b *code.Builder) {
			op := OpEval
			if _, ok := c.imm.(prim.RuleCall); ok {
				op = prim.OpCallRule
			}
			b.Let("v", code.CI(op, c.imm))
		})
		err := CheckCalls(m, actions, func(rule int) *code.Func {
			if rule > 5 {
				return nil
			}
			return m.Funcs[rule]
		})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want an error with %q", c.name, err, c.want)
		}
	}
}

// TestStringNodeTypes checks that the verifier rejects a string node type that has fields, members or elements.
func TestStringNodeTypes(t *testing.T) {
	for _, s := range []*code.StaticType{
		{Name: "T", String: true, Fields: []code.Param{code.P("X", code.TStatic("A"))}},
		{Name: "T", String: true, Members: []string{"A"}},
		{Name: "T", String: true, Elem: code.TStatic("A")},
	} {
		m := testExec(nil, func(*code.Builder) {})
		m.Statics = append(m.Statics, s)
		if err := code.Verify(m); err == nil || !strings.Contains(err.Error(), "a string node type with fields, members or elements") {
			t.Errorf("%+v: %v", s, err)
		}
	}
}

// TestHeldTypes checks that the verifier rejects a held static type that is not a join that holds a string node type.
func TestHeldTypes(t *testing.T) {
	for _, s := range []*code.StaticType{
		{Name: "T", Members: []string{"A", "B"}, Held: true},
		{Name: "T", String: true, Held: true},
		{Name: "T", Fields: []code.Param{code.P("X", code.TStatic("A"))}, Held: true},
	} {
		m := testExec(nil, func(*code.Builder) {})
		m.Statics = append(m.Statics, s)
		if err := code.Verify(m); err == nil || !strings.Contains(err.Error(), "held but not a join that holds a string node type") {
			t.Errorf("%+v: %v", s, err)
		}
	}
}
