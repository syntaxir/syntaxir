package state

import (
	"syntaxir.dev/sxir/pkg/runtime/input"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestOperatorsRuleBuildUnusedOperator checks the application of a span-valued operator line
// (OperatorsRuleLine.Span): the operator's value is the string node of the input of its match, one
// node taken when the operator is applied; where the line's action does not read $op (OpUnused), the
// application takes no node, and the operator has no value.
func TestOperatorsRuleBuildUnusedOperator(t *testing.T) {
	for _, unused := range []bool{false, true} {
		p := &Parser{Input: NewInput("1+2", input.CodePoints)}
		lhs := p.NewNode(nodes.Data{Kind: valueimpl.MatchKind, Start: 0, End: 1, Text: "1", Terminal: true})
		rhs := p.NewNode(nodes.Data{Kind: valueimpl.MatchKind, Start: 2, End: 3, Text: "2", Terminal: true})
		var op any
		act := func(ctx *EvalCtx) (any, error) {
			for l := ctx.Locals; l != nil; l = l.Next {
				if l.Name == "op" {
					op = l.Val
				}
			}
			return lhs, nil
		}
		l := &OperatorsRuleLine{Scope: &program.Scope{}, Act: act, Span: true, OpUnused: unused}
		a := &OperatorsRuleAttempt{Op: &OperatorsRuleOp{Kind: program.OpInfix, Line: l}, Start: 1, End: 2}
		p.Pos = 3
		free := len(p.NodeSlab)
		if v := p.OperatorsRuleBuild(&Rule{}, a, lhs, rhs); v != lhs {
			t.Fatalf("unused %t: the application is %v, want the value of the action", unused, v)
		}
		taken := free - len(p.NodeSlab)
		if unused {
			if taken != 0 || op != nil {
				t.Errorf("an unused operator took %d nodes, and the action saw %v; want none and no value", taken, op)
			}
			continue
		}
		n, _ := op.(*valueimpl.Node)
		if taken != 1 || n == nil || nodes.D(n).Text != "+" || nodes.D(n).Start != 1 || nodes.D(n).End != 2 {
			t.Errorf("a read operator took %d nodes, and the action saw %v; want one, the string node of \"+\" at 1", taken, op)
		}
	}
}
