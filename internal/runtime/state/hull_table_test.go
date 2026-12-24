package state

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestEngineValueHullTable runs the hull table (conform.HullCases) on the engine's composition hull
// (actionHull, printed from Exec IR), through the methods that the backends call to make a tuple and a list.
func TestEngineValueHullTable(t *testing.T) {
	for _, controlled := range []bool{false, true} {
		prog := &SharedProgram{}
		InitSharedProgram(prog, compiletest.Program(t, "@start\nrule main = \"a\"\n", check.Options{}).Runtime())
		p := &Parser{Prog: prog, Input: NewInput(conform.BuiltinInput, input.Bytes)}
		if controlled {
			p.Control = NewBudgetControl(nil, runtime.Limits{Compute: 1 << 62})
		}
		c := &EvalCtx{P: p, Start: conform.StructRuleStart, End: conform.StructRuleEnd}
		text := p.NewNode(valueimpl.NewString(valueimpl.MatchKind, 2, 4, "xyz", valueimpl.FlagTerminal))
		vals := map[string]any{
			conform.MemberNil:     nil,
			conform.MemberInt:     1,
			conform.BuiltinString: "ab",
			conform.BuiltinText:   text,
			conform.BuiltinNode:   p.NewNode(valueimpl.NewData(valueimpl.SeqKind, 2, 5, 0).WithElems([]*valueimpl.Node{text, text})),
			conform.StructLate:    p.NewNode(valueimpl.NewString(valueimpl.MatchKind, 7, 9, "q", valueimpl.FlagTerminal)),
		}
		// The engine's actionHull counts no unit: the code of an action counts the elements of a hull
		// itself (HULL), which the action charge goldens check. So the table's steps, which a target whose
		// hull charges them checks, are not checked here, and the composition must count nothing.
		err := conform.RunHulls("engine", false, func(kind string, elems []string) (string, int) {
			var kids []*valueimpl.Node
			for _, e := range elems {
				n, err := element(c, kind, vals[e])
				if err != nil {
					return "error: " + err.Error(), 0
				}
				kids = append(kids, n)
			}
			var n *valueimpl.Node
			if kind == "tuple" {
				n = c.TupleNode(kids)
			} else {
				n = c.NewList(valueimpl.SeqOf(kids))
			}
			rng := fmt.Sprintf("%d-%d", nodes.D(n).Start, nodes.D(n).End)
			var before uint64
			if controlled {
				before = p.Control.Used
			}
			p.actionHull(c, kind == "tuple", valueimpl.SeqOf(nodes.D(n).MaterializeElems(valueimpl.ShiftHeap)))
			if controlled {
				if units := p.Control.Used - before; units != 0 {
					t.Errorf("%s(%v): counted %d units, want 0", kind, elems, units)
				}
			}
			return rng, 0
		})
		if err != nil {
			t.Errorf("controlled=%v: %v", controlled, err)
		}
	}
}
