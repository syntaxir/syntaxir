package typedlower

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// TestUnsetSaves checks which saves of captures and their restores become assignments of null: a save that runs
// before any assignment of its capture and outside every loop, of a local that only such saves assign and that
// only whole assignments read.
func TestUnsetSaves(t *testing.T) {
	// other is no local of the function, so that an assignment of it is no save.
	value := code.L("other")
	for _, c := range []struct {
		name string
		body func(b *code.Builder)
		want string
	}{
		{"before the capture", func(b *code.Builder) {
			b.Set("x", code.L("k"))
			b.Block("alt", func(b *code.Builder) {
				b.Set("k", value)
				b.If(code.L("c"), func(b *code.Builder) { b.Set("k", code.L("x")); b.Exit("alt") })
			})
			b.Set("out", code.L("k"))
		}, "x=null k=other k=null out=k"},
		{"after the capture", func(b *code.Builder) {
			b.Set("k", value)
			b.Set("x", code.L("k"))
			b.Set("k", code.L("x"))
		}, "k=other x=k k=x"},
		{"after the capture in a branch", func(b *code.Builder) {
			b.If(code.L("c"), func(b *code.Builder) { b.Set("k", value) })
			b.Set("x", code.L("k"))
			b.Set("k", code.L("x"))
		}, "k=other x=k k=x"},
		{"in a loop", func(b *code.Builder) {
			b.Loop("l", func(b *code.Builder) {
				b.Set("x", code.L("k"))
				b.Set("k", value)
				b.Set("k", code.L("x"))
			})
		}, "x=k k=other k=x"},
		{"save local assigned elsewhere", func(b *code.Builder) {
			b.Set("x", code.L("k"))
			b.Set("x", value)
			b.Set("k", code.L("x"))
		}, "x=k x=other k=x"},
		{"save local read in an expression", func(b *code.Builder) {
			b.Set("x", code.L("k"))
			b.Set("out", code.Not(code.L("x")))
		}, "x=k out=?"},
		{"protected body", func(b *code.Builder) {
			b.Set("x", code.L("k"))
			b.Protect(func(b *code.Builder) { b.Set("k", code.L("x")) }, func(b *code.Builder) {})
		}, "x=k k=x"},
	} {
		f := code.NewModule("m").AddFunc("f", nil, nil, nil, c.body)
		for _, n := range []string{"k", "x", "out"} {
			f.Locals = append(f.Locals, code.Param{Name: n, Type: code.THandle(prim.TValue)})
		}
		unsetSaves(f)
		var got []string
		code.Walk(f.Body, func(s code.Stmt) {
			if st, ok := s.(*code.Set); ok {
				got = append(got, fmt.Sprintf("%s=%s", st.Dst[0].Name, savedFrom(st.Values[0])))
			}
		}, nil)
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s: %q, want %q", c.name, g, c.want)
		}
	}
}

// savedFrom names the value e of an assignment: a local, null, or ? for anything else.
func savedFrom(e code.Expr) string {
	switch {
	case isNull(e):
		return "null"
	case isLocalExpr(e):
		return e.(*code.Local).Name
	}
	return "?"
}

func isLocalExpr(e code.Expr) bool { _, ok := e.(*code.Local); return ok }
