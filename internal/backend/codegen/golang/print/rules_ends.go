package print

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// OperatorsEnds names the functions that make the values of an Operators Rule of a Node table whose rules
// have ends of their own (flowplan.EndingRules).
type OperatorsEnds struct {
	// Apply is the function that applies the operator of a match (compose.OpApply), and Lines those that make
	// the values of the operand lines (compose.OpEndLine) by line number.
	Apply string
	Lines map[int]string
}

// operatorsEnds prints the functions of the ends of the lines of the Operators Rule r, whose Core IR is co,
// and returns their names, or nil if the table asks for no ends. The library's general
// application and general end of a line decide at each call, from the entry of the line, what a function here
// holds as constants: the actions are evaluated in place, over the captures, the operands and the range
// alone, and the form of each result decides how it becomes the value (plandata.LineEnd). An operator whose
// line has only the general end is applied by the library.
func (g *Generator) operatorsEnds(r *common.Rule, co *core.OperatorsRule) *OperatorsEnds {
	if co == nil || g.table.IR.LineEnds == nil {
		return nil
	}
	suffix := fmt.Sprintf("%s%d", exportName(g.IRTable()), r.ID)
	e := &OperatorsEnds{Lines: map[int]string{}}
	for i, l := range co.Operands {
		end, ok := g.table.IR.LineEnds[l]
		if !ok {
			continue
		}
		name := fmt.Sprintf("operand%dOf%s", i, suffix)
		e.Lines[i] = name
		fmt.Fprintf(&g.Methods, "// %s: the value of the operand line %d, which matched from the offset start to the position with the value v and the captures of f.\nfunc %s(p *Parser, f *CaptureFrame, v *StoredNode, start int) *StoredNode {\n", r.Name, i, name)
		if end.Form == plandata.LinePass {
			fmt.Fprintf(&g.Methods, "\treturn p.FinishLine(%s[%d], v)\n}\n\n", g.tableVar(), r.ID)
			continue
		}
		g.Methods.WriteString(g.lineEnd(l, end, "f", "p.At(start)", "p.At(p.Pos)", "", "") + "}\n\n")
	}
	var cases strings.Builder
	for _, op := range co.Ops {
		end, ok := g.table.IR.LineEnds[op.Line]
		if !ok {
			continue
		}
		start, stop := "p.OperatorStart(lhs, a.Start)", "p.At(p.Pos)"
		switch op.Kind {
		case ast.Prefix:
			start = "p.At(a.Start)"
		case ast.Postfix:
			stop = "p.At(a.End)"
		}
		node := ""
		if end.Operator {
			node = "op := p.OperatorNode(a.Start, a.End)\n"
		}
		convert := ""
		if r.OpNodeType != "" {
			convert = fmt.Sprintf("p.FinishOperator(%s[%d], ", g.tableVar(), r.ID)
		}
		fmt.Fprintf(&cases, "\tcase %d:\n%s", op.ID, g.lineEnd(op.Line, end, "a.Frame", start, stop, node, convert))
	}
	if cases.Len() == 0 {
		e.Apply = ""
		return e
	}
	e.Apply = "applyOf" + suffix
	fmt.Fprintf(&g.Methods, "// %s: the application of the operator of the match a to lhs and rhs.\nfunc %s(p *Parser, a *OperatorsRuleAttempt, lhs, rhs *StoredNode) *StoredNode {\n\tswitch a.Op.Id {\n%s\t}\n\treturn p.OperatorsRuleBuild(%s[%d], a, lhs, rhs)\n}\n\n",
		r.Name, e.Apply, cases.String(), g.tableVar(), r.ID)
	return e
}

// lineEnd returns the statements that return the value of the line l with the end end, whose captures the
// frame frame holds and whose value has the range from start to stop, in positions. op declares the value of
// the operator, if the action reads it, and convert begins the call that converts the value, or is empty.
func (g *Generator) lineEnd(l *core.OpLine, end plandata.LineEnd, frame, start, stop, op, convert string) string {
	caps := g.caps
	defer func() { g.caps = caps }()
	g.caps = map[string]string{"lhs": "UnboxNode(lhs)", "rhs": "UnboxNode(rhs)", "op": "UnboxNode(op)"}
	for i, s := range l.Scope {
		g.caps[s.Name] = fmt.Sprintf("UnboxNode(%s.Vals[%d])", frame, i)
	}
	stmts, res := g.actionStmts(g.LineSite(l), check.NewScope(), nil, true)
	var b strings.Builder
	fmt.Fprintf(&b, "from, to := %s, %s\n%s", start, stop, op)
	context := end.Records
	identifiers([]byte(stmts), func(id string) { context = context || id == "c" })
	if context {
		b.WriteString("c := p.LineCtx(from, to)\n")
	}
	b.WriteString(stmts)
	if end.Records {
		b.WriteString("c.DropCreated()\n")
	}
	finish := map[plandata.LineForm]string{plandata.LineMade: "FinishMade", plandata.LineRead: "FinishRead", plandata.LineScalar: "FinishBox"}[end.Form]
	value := fmt.Sprintf("p.%s(%s, from, to)", finish, res)
	if convert != "" {
		value = convert + value + ")"
	}
	fmt.Fprintf(&b, "return %s\n", value)
	return b.String()
}
