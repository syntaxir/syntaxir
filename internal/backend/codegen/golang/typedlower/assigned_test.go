package typedlower

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// TestUnassigned checks the locals that a read may reach unassigned on the shapes of rule bodies: branches, loops
// with breaks and continues, labeled blocks, failed calls of rules, and assignments of null.
func TestUnassigned(t *testing.T) {
	value := code.L("other")
	set := func(b *code.Builder, name string) { b.Set(name, value) }
	read := func(b *code.Builder, name string) { b.Set("out", code.L(name)) }
	// call is if x, ok = callRule; !ok { exit fail }.
	call := func(b *code.Builder, leave func(b *code.Builder)) {
		then := code.Stmts(&code.Func{}, leave)
		b.Append(&code.If{
			Init: &code.Set{Dst: []code.Place{{Name: "x"}, {Name: "ok"}}, Values: []code.Expr{code.CI(prim.OpCallRule, prim.RuleCall{})}},
			Cond: code.Not(code.L("ok")), Then: &code.Block{Stmts: then}})
	}
	for _, c := range []struct {
		name string
		body func(b *code.Builder)
		want string
	}{
		{"assigned", func(b *code.Builder) { set(b, "x"); read(b, "x") }, ""},
		{"not assigned", func(b *code.Builder) { read(b, "x"); set(b, "x") }, "x"},
		{"null", func(b *code.Builder) {
			set(b, "x")
			b.Set("x", code.Null(code.THandle(prim.TValue)))
			read(b, "x")
		}, "x"},
		{"one branch", func(b *code.Builder) {
			b.If(code.L("c"), func(b *code.Builder) { set(b, "x") })
			read(b, "x")
		}, "x"},
		{"both branches", func(b *code.Builder) {
			b.IfElse(code.L("c"), func(b *code.Builder) { set(b, "x") }, func(b *code.Builder) { set(b, "x") })
			read(b, "x")
		}, ""},
		{"exit past the assignment", func(b *code.Builder) {
			b.Block("l", func(b *code.Builder) {
				b.If(code.L("c"), func(b *code.Builder) { b.Exit("l") })
				set(b, "x")
			})
			read(b, "x")
		}, "x"},
		{"exit to a fail that reads nothing", func(b *code.Builder) {
			b.Block("fail", func(b *code.Builder) {
				b.If(code.L("c"), func(b *code.Builder) { b.Exit("fail") })
				set(b, "x")
				read(b, "x")
			})
		}, ""},
		{"loop that may not run", func(b *code.Builder) {
			b.For("l", nil, code.L("c"), nil, func(b *code.Builder) { set(b, "x") })
			read(b, "x")
		}, "x"},
		{"null around a loop", func(b *code.Builder) {
			set(b, "x")
			b.Loop("l", func(b *code.Builder) {
				read(b, "x")
				b.If(code.L("c"), func(b *code.Builder) { b.Break("l") })
				b.Set("x", code.Null(code.THandle(prim.TValue)))
			})
		}, "x"},
		{"continue past the assignment", func(b *code.Builder) {
			set(b, "x")
			b.Loop("l", func(b *code.Builder) {
				b.Set("x", code.Null(code.THandle(prim.TValue)))
				b.If(code.L("c"), func(b *code.Builder) { b.Continue("l") })
				set(b, "x")
				b.Break("l")
			})
			read(b, "x")
		}, ""},
		{"call", func(b *code.Builder) {
			b.Block("fail", func(b *code.Builder) {
				call(b, func(b *code.Builder) { b.Exit("fail") })
				read(b, "x")
			})
		}, ""},
		{"failed call", func(b *code.Builder) {
			b.Block("fail", func(b *code.Builder) {
				call(b, func(b *code.Builder) { read(b, "x"); b.Exit("fail") })
			})
		}, "x"},
		{"protected body", func(b *code.Builder) {
			b.Protect(func(b *code.Builder) { set(b, "x") }, func(b *code.Builder) {})
		}, "x"},
	} {
		f := code.NewModule("m").AddFunc("f", nil, nil, nil, c.body)
		got := strings.Join(slices.Sorted(maps.Keys(unassigned(f, map[string]bool{"x": true}))), " ")
		if got != c.want {
			t.Errorf("%s: unassigned %q, want %q", c.name, got, c.want)
		}
	}
}

// TestUnwritten checks the locals that a read may reach after a failed call into them, before the next assignment:
// null is a value there, and a call that the predicate leaves out writes its place where it fails.
func TestUnwritten(t *testing.T) {
	read := func(b *code.Builder) { b.Set("out", code.L("x")) }
	null := func(b *code.Builder) { b.Set("x", code.Null(code.THandle(prim.TValue))) }
	call := func(b *code.Builder, rule int, leave func(b *code.Builder)) {
		b.Append(&code.If{
			Init: &code.Set{Dst: []code.Place{{Name: "x"}, {Name: "ok"}}, Values: []code.Expr{code.CI(prim.OpCallRule, prim.RuleCall{Rule: rule})}},
			Cond: code.Not(code.L("ok")), Then: &code.Block{Stmts: code.Stmts(&code.Func{}, leave)}})
	}
	for _, c := range []struct {
		name string
		body func(b *code.Builder)
		want string
	}{
		{"before any assignment", read, ""},
		{"after success", func(b *code.Builder) {
			b.Block("fail", func(b *code.Builder) { call(b, 1, func(b *code.Builder) { b.Exit("fail") }); read(b) })
		}, ""},
		{"after failure", func(b *code.Builder) {
			b.Block("next", func(b *code.Builder) { call(b, 1, func(b *code.Builder) { b.Exit("next") }) })
			read(b)
		}, "x"},
		{"after the failure of another rule", func(b *code.Builder) {
			b.Block("next", func(b *code.Builder) { call(b, 2, func(b *code.Builder) { b.Exit("next") }) })
			read(b)
		}, ""},
		{"null on the failing way", func(b *code.Builder) {
			b.Block("next", func(b *code.Builder) { call(b, 1, func(b *code.Builder) { null(b); b.Exit("next") }) })
			read(b)
		}, ""},
		{"round a loop", func(b *code.Builder) {
			b.Loop("l", func(b *code.Builder) {
				b.If(code.L("c"), func(b *code.Builder) { read(b); b.Break("l") })
				call(b, 1, func(b *code.Builder) { b.Continue("l") })
			})
		}, "x"},
		{"round a loop that assigns first", func(b *code.Builder) {
			b.Loop("l", func(b *code.Builder) {
				null(b)
				b.If(code.L("c"), func(b *code.Builder) { read(b); b.Break("l") })
				call(b, 1, func(b *code.Builder) { b.Continue("l") })
			})
		}, ""},
		{"result after failure", func(b *code.Builder) {
			b.Block("next", func(b *code.Builder) { call(b, 1, func(b *code.Builder) { b.Exit("next") }) })
		}, "x"},
		{"result after success", func(b *code.Builder) {
			call(b, 1, func(b *code.Builder) { b.Exit("body") })
		}, ""},
	} {
		f := code.NewModule("m").AddFunc("f", nil, nil, nil, c.body)
		f.Body.Label = "body"
		if strings.HasPrefix(c.name, "result ") { // the end of the body reads x
			f.Attrs = &prim.Attrs{Result: "x"}
		}
		got := unwritten(f, map[string]bool{"x": true}, func(c *code.Call) bool { return c.Imm.(prim.RuleCall).Rule == 1 })
		if got := strings.Join(slices.Sorted(maps.Keys(got)), " "); got != c.want {
			t.Errorf("%s: unwritten %q, want %q", c.name, got, c.want)
		}
	}
}
