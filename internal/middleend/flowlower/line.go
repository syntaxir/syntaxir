package flowlower

import (
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
)

// LineEnds returns the ends of their own of the lines of the Operators Rules of the table ir that make a
// value (plandata.TableIR.LineEnds), as the forms of the actions of its Action module decide them.
func LineEnds(ir *plandata.TableIR) map[*core.OpLine]plandata.LineEnd {
	m := ir.Actions.Module()
	if m == nil || !ir.Opts.Node || !ir.Values {
		return nil
	}
	funcs, inPlace, _ := action.SiteFuncs(m)
	l := lineEnds{m: m, sites: core.ActionSitesOf(ir.M), funcs: funcs, inPlace: inPlace}
	ends := map[*core.OpLine]plandata.LineEnd{}
	for _, r := range ir.M.Rules {
		if r == nil || r.Finish.Kind == core.FinishNone {
			continue
		}
		o, ok := r.Body.(*core.OperatorsRule)
		if !ok {
			continue
		}
		for _, line := range o.Operands {
			if end, ok := l.operand(line); ok {
				ends[line] = end
			}
		}
		for _, op := range o.Ops {
			if end, ok := l.operator(op.Line); ok {
				ends[op.Line] = end
			}
		}
	}
	return ends
}

// lineEnds decides the ends of the lines of a table: the Action module of the table, the sites of its actions
// and the functions of the sites by number (action.SiteFuncs).
type lineEnds struct {
	m              *code.Module
	sites          *core.ActionSites
	funcs, inPlace map[int]*code.Func
}

// operand returns the end of its own of the operand line l, or false if it has none.
func (e *lineEnds) operand(l *core.OpLine) (plandata.LineEnd, bool) {
	if l.Action != nil {
		return e.action(l)
	}
	return plandata.LineEnd{Form: plandata.LinePass}, len(l.Scope) == 0 && l.Shape.ScopePasses()
}

// operator returns the end of its own of the application of an operator whose line is l, or false if it has
// none: an application without an action, the node of the operands and the operator, has the general end, and so
// has one whose action reads the value of an operator that is not the string node of its match.
func (e *lineEnds) operator(l *core.OpLine) (plandata.LineEnd, bool) {
	if l.Action == nil {
		return plandata.LineEnd{}, false
	}
	reads := readsOperator(l.Action)
	if reads && !l.Span {
		return plandata.LineEnd{}, false
	}
	end, ok := e.action(l)
	end.Operator = reads
	return end, ok
}

// readsOperator reports whether the action expression t of an operator line reads the operator ($op).
func readsOperator(t core.ActionExpr) bool {
	reads := false
	core.WalkActionExpr(t, func(t core.ActionExpr) {
		x, ok := t.(*core.Local)
		reads = reads || ok && x.Kind == core.LocalOp
	})
	return reads
}

// action returns the end of the line l, which has an action, or false if the action has no function that
// evaluates it in place, or where only the run time can tell whether
// the result is a struct that the action made (resultAny).
func (e *lineEnds) action(l *core.OpLine) (plandata.LineEnd, bool) {
	site := e.sites.Of(l)
	f := e.funcs[site]
	if f == nil || e.inPlace[site] == nil {
		return plandata.LineEnd{}, false
	}
	res := actionResultOf(l.Action, action.Records(e.m, f))
	end := plandata.LineEnd{Records: res.records}
	switch res.form {
	case resultMade:
		end.Form = plandata.LineMade
	case resultScalar:
		end.Form = plandata.LineScalar
	case resultRead:
		end.Form = plandata.LineRead
	default:
		return plandata.LineEnd{}, false
	}
	return end, true
}
