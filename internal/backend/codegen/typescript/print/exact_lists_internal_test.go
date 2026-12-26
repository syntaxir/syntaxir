package print

import (
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// TestExactListsDisqualify checks which lists exactLists builds as a literal: the list of a sequence
// whose values stay as they were appended, and none whose literal would differ from the list that the
// pushes build.
func TestExactListsDisqualify(t *testing.T) {
	t.Parallel()
	l := func(n string) code.Expr { return &code.Local{Name: n} }
	set := func(dst string, x code.Expr) code.Stmt {
		return &code.Set{Dst: []code.Place{{Name: dst}}, Values: []code.Expr{x}}
	}
	newVals := func() code.Stmt { return set("k", &code.Call{Callee: prim.OpNewVals, Imm: prim.Room(2)}) }
	push := func(v string, spread bool) code.Stmt {
		return set("k", &code.Call{Callee: prim.OpAppend, Imm: prim.Spread(spread), Args: []code.Expr{l("k"), l(v)}})
	}
	node := set("n", &code.Call{Callee: prim.OpNewBranchNode, Imm: prim.List(false), Args: []code.Expr{l("s"), l("k")}})
	use := func(n string) code.Stmt {
		return &code.Do{Call: &code.Call{Callee: prim.OpSkipValue, Args: []code.Expr{l(n)}}}
	}
	cases := []struct {
		name  string
		stmts []code.Stmt
		want  []string
	}{
		{"exact", []code.Stmt{newVals(), push("a", false), push("b", false), node}, []string{"a", "b"}},
		{"value assigned again", []code.Stmt{newVals(), push("a", false), set("a", l("b")), push("b", false), node}, nil},
		{"value assigned in a nested statement", []code.Stmt{newVals(), push("a", false), &code.If{Cond: l("c"), Then: &code.Block{Stmts: []code.Stmt{set("a", l("b"))}}}, push("b", false), node}, nil},
		{"second reader", []code.Stmt{newVals(), push("a", false), use("k"), push("b", false), node}, nil},
		{"spread", []code.Stmt{newVals(), push("a", false), push("b", true), node}, nil},
		{"no node", []code.Stmt{newVals(), push("a", false), use("k")}, nil},
		{"list assigned again", []code.Stmt{newVals(), push("a", false), set("k", l("j")), node}, nil},
		{"node in a nested block", []code.Stmt{newVals(), push("a", false), &code.Block{Stmts: []code.Stmt{node}}}, []string{"a"}},
		{"node in a loop that assigns a value", []code.Stmt{newVals(), push("a", false), &code.Loop{Body: &code.Block{Stmts: []code.Stmt{node, set("a", l("b"))}}}}, nil},
	}
	for _, c := range cases {
		got := exactLists(&code.Func{Body: &code.Block{Stmts: c.stmts}})["k"]
		if len(got) != len(c.want) || (c.want == nil) != (got == nil) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			}
		}
	}
}
