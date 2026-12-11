package state

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/internal/testing/valuetest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// engineMemberCanon returns the canonical form of a value of the engine (conform.MemberCanon).
func engineMemberCanon(x any) string {
	switch x := x.(type) {
	case nil:
		return conform.MemberCanon("nil", nil, nil)
	case int:
		return conform.MemberCanon("int", x, nil)
	case string:
		return conform.MemberCanon("string", x, nil)
	case bool:
		return conform.MemberCanon("bool", x, nil)
	case *valueimpl.Node:
		if x == nil {
			return conform.MemberCanon("nil", nil, nil)
		}
		var elems []string
		for _, k := range valuetest.Elems(nodes.D(x)) {
			elems = append(elems, engineMemberCanon(nodes.UnboxNode(k)))
		}
		switch nodes.D(x).Kind {
		case valueimpl.BoxKind:
			return "box " + engineMemberCanon(nodes.D(x).Box)
		case valueimpl.ListValueKind:
			return conform.MemberCanon("list", nil, elems)
		case valueimpl.TupleValueKind:
			return conform.MemberCanon("tuple", nil, elems)
		}
		return x.Type()
	}
	panic("not a value of the engine")
}

// engineMemberFixture returns an evaluation context of a parser of a program that declares the struct
// types of the member table, with a budget control if controlled, and the values of the fixture.
func engineMemberFixture(t *testing.T, controlled bool) (*EvalCtx, map[string]any) {
	t.Helper()
	var src strings.Builder
	for _, s := range []string{"type Inner = { N int }", "type S = { A int; B string; L []int; T (int, string); In Inner }"} {
		src.WriteString(s + "\n")
	}
	src.WriteString("@start\nrule main = \"a\"\n")
	prog := &SharedProgram{}
	InitSharedProgram(prog, compiletest.Program(t, src.String(), check.Options{}).Runtime())
	for _, s := range conform.MemberStructs {
		for _, f := range s.Fields {
			if got := prog.StructZeroOf(s.Name).Zeros[f[0]]; got != f[1] {
				t.Fatalf("%s.%s has the zero descriptor %q, not %q of the member table", s.Name, f[0], got, f[1])
			}
		}
	}
	p := &Parser{Prog: prog}
	// The fixture has no text, so its positions are abstract byte offsets, as the call harness has them.
	p.Input.Unit = input.Bytes
	if controlled {
		p.Control = NewBudgetControl(nil, runtime.Limits{Compute: 1 << 62})
	}
	c := &EvalCtx{P: p}
	node := p.NewNode(nodes.Data{Kind: valueimpl.SeqKind, Start: 2, End: 5})
	valueimpl.SetField(&nodes.D(node).Fields, "y", p.NewNode(nodes.Data{Kind: valueimpl.BoxKind, Box: 7}))
	empty, err := c.NewStruct("S", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	set, err := c.NewStruct("S", []string{"A", "B"}, []any{3, "x"})
	if err != nil {
		t.Fatal(err)
	}
	return c, map[string]any{
		conform.MemberNil:   nil,
		conform.MemberInt:   1,
		conform.MemberNode:  node,
		conform.MemberEmpty: empty,
		conform.MemberSet:   set,
		conform.MemberList:  c.ListNode(nil),
	}
}

// TestEngineValueMemberTable runs the member table (conform.MemberCases) on the engine's composition
// member (actionMember, printed from Exec IR), through Member, which the backends call.
func TestEngineValueMemberTable(t *testing.T) {
	for _, controlled := range []bool{false, true} {
		c, vals := engineMemberFixture(t, controlled)
		err := conform.RunMembers("engine", func(v, member string) string {
			got, err := c.Member(vals[v], member)
			if err != nil {
				return "error: " + err.Error()
			}
			return engineMemberCanon(got)
		})
		if err != nil {
			t.Errorf("controlled=%v: %v", controlled, err)
		}
	}
}
