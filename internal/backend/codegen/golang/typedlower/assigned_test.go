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
