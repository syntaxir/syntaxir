package print

import (
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
)

// TestStepLowerLiveness checks the fields that stepLower keeps after each suspension, the tail calls
// and the functions it refuses.
func TestStepLowerLiveness(t *testing.T) {
	t.Parallel()
	l := func(n string) code.Expr { return &code.Local{Name: n} }
	set := func(dst string, x code.Expr) code.Stmt {
		return &code.Set{Dst: []code.Place{{Name: dst}}, Values: []code.Expr{x}}
	}
	call := func() *code.Call { return &code.Call{Callee: "call"} }
	use := func(n string) code.Stmt { return &code.Do{Call: &code.Call{Callee: "use", Args: []code.Expr{l(n)}}} }
	target := &stepTarget{
		suspends: func(c *code.Call) bool { return c.Callee == "call" },
		pair:     func(n string) string { return n },
	}
	locals := []code.Param{{Name: "x", Type: code.TInt}, {Name: "v", Type: code.TInt}, {Name: "c", Type: code.TBool}}
	cases := []struct {
		name string
		body []code.Stmt
		// live holds the fields stored at each suspension, in order; tail the suspensions that are tail calls.
		live [][]string
		tail []bool
		err  string
	}{
		{"read after", []code.Stmt{set("x", l("a")), set("v", call()), use("x")}, [][]string{{"x"}}, []bool{false}, ""},
		{"assigned before read", []code.Stmt{set("x", l("a")), set("v", call()), set("x", l("v")), use("x")}, [][]string{nil}, []bool{false}, ""},
		{"assigned on one path", []code.Stmt{set("x", l("a")), set("v", call()),
			&code.If{Cond: l("c"), Then: &code.Block{Stmts: []code.Stmt{set("x", l("v"))}}}, use("x")}, [][]string{{"c", "x"}}, []bool{false}, ""},
		// The cleanup reads x, which the body assigns after the call: an exception that unwinds the frame
		// suspended at the call runs the cleanup on the x assigned before it.
		{"cleanup after a suspension", []code.Stmt{set("x", l("a")), &code.Protect{
			Body:    &code.Block{Stmts: []code.Stmt{set("v", call()), set("x", l("v"))}},
			Finally: &code.Block{Stmts: []code.Stmt{use("x")}},
		}}, [][]string{{"x"}}, []bool{false}, ""},
		{"tail", []code.Stmt{set("x", l("a")), set("v", call()), &code.Return{Values: []code.Expr{l("v")}}}, [][]string{nil}, []bool{true}, ""},
		{"tail in a cleanup", []code.Stmt{&code.Protect{
			Body:    &code.Block{Stmts: []code.Stmt{set("v", call()), &code.Return{Values: []code.Expr{l("v")}}}},
			Finally: &code.Block{Stmts: []code.Stmt{use("x")}},
		}}, [][]string{{"x"}}, []bool{false}, ""},
		{"loop", []code.Stmt{set("x", l("a")), &code.Loop{Label: "L", Cond: l("c"), Body: &code.Block{Stmts: []code.Stmt{
			set("v", call()), use("x"), &code.If{Cond: l("v"), Then: &code.Block{Stmts: []code.Stmt{&code.Break{Label: "L"}}}},
		}}}, use("v")}, [][]string{{"c", "x"}}, []bool{false}, ""},
		{"suspending condition", []code.Stmt{&code.Loop{Label: "L", Cond: &code.Binary{Op: "&&", X: l("c"), Y: call()}, Body: &code.Block{Stmts: []code.Stmt{use("x")}}}},
			[][]string{{"c", "x"}}, []bool{false}, ""},
		{"operands before the call", []code.Stmt{&code.Return{Values: []code.Expr{&code.Binary{Op: "+", X: &code.Call{Callee: "pos"}, Y: call()}}}},
			[][]string{{"st1"}}, []bool{false}, ""},
		{"assertion", []code.Stmt{&code.Assert{Cond: call()}}, nil, nil, "an assertion suspends"},
	}
	for _, c := range cases {
		f := &code.Func{Name: "f", Locals: locals, Body: &code.Block{Stmts: c.body}}
		sf, err := stepLower(f, target)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%s: error %v, want %q", c.name, err, c.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if len(sf.susps) != len(c.live) {
			t.Errorf("%s: %d suspensions, want %d", c.name, len(sf.susps), len(c.live))
			continue
		}
		for i, sp := range sf.susps {
			if !slices.Equal(sp.live, c.live[i]) {
				t.Errorf("%s: suspension %d stores %v, want %v", c.name, i, sp.live, c.live[i])
			}
			if sp.tail != c.tail[i] {
				t.Errorf("%s: suspension %d tail %v, want %v", c.name, i, sp.tail, c.tail[i])
			}
		}
	}
}
