package flowlower

import (
	"fmt"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
)

// Rule ends.
//
// The value of a rule is made after its body matched, from the value of the body and the captures. A
// flat function ends with that itself (lowerer.finish). A framed function matches the body only, and
// the end of its rule is a function of its own (lowerdata.End), which does what the facts of the rule
// leave to do: the kind of its finish, the form of its action expression, the shape of its body, the
// slots of its scope and its node type are all constants of the grammar. The function reads each
// capture by its slot (flow.frameVal) from its frame parameter, and names the range of the rule by its
// start and the position, so that a target that keeps the captures and the position elsewhere can
// print the same function.

// HasEnd reports whether the rule r has an end of its own in the Node runtime: a rule that makes a
// value, unless it is an Operators Rule, whose runtime folds the value that its action takes.
func HasEnd(r *core.Rule) bool {
	_, ops := r.Body.(*core.OperatorsRule)
	return !ops && r.Finish.Kind != core.FinishNone
}

// lowerEnd lowers the end of the rule r, for which HasEnd holds, to the function name.
func lowerEnd(m *core.Module, sites *core.ActionSites, tb *tables, r *core.Rule, name string, opts lowerdata.Options) (*code.Module, error) {
	if !HasEnd(r) {
		return nil, fmt.Errorf("rule %s has no end of its own", r.Name)
	}
	if !opts.Node {
		return nil, fmt.Errorf("rule %s: a rule end in a typed table", r.Name)
	}
	l := newLowerer(m, sites, tb, opts, name, &flow.Attrs{Rule: r.ID, End: true, Node: true,
		Start: "start", Result: "v", Ctx: "c", Body: "b", Captures: "f",
		Document: opts.Document, Traced: opts.Traced})
	if opts.TextRules && core.TextRule(r) {
		// The body made no value. The end makes the one that the general end makes of a terminal of the
		// match, as a text capture of the rule does (captured).
		l.set(l.at.Result, call(flow.OpTextValue, prim.RuleOf(r.ID), use(l.at.Start)))
	} else {
		l.finishRule(r)
	}
	return l.module(nil)
}

// finishRule makes the value of the rule r in a rule end, leaving it in the Result variable.
func (l *lowerer) finishRule(r *core.Rule) {
	f := l.at
	switch r.Finish.Kind {
	case core.FinishAction:
		l.finishAction(r)
	case core.FinishSplice:
		l.set(f.Result, use(f.Body))
	case core.FinishScope:
		l.set(f.Result, l.scopeEnd(r.Finish.Shape))
		if len(r.Scope) > 0 {
			l.set(f.Result, call(flow.OpAttachFrame, prim.Attach{Names: &prim.Names{List: core.SlotNames(r.Scope)}, Frame: true, Own: true}, use(f.Result), use(f.Start), use(f.Captures)))
		}
		// The conversion to the node type of the rule takes the node of the body in place, so it is
		// part of the operation that ends the ownership of that node.
		l.set(f.Result, call(flow.OpFinishScope, prim.RuleOf(r.ID), use(f.Result)))
		return
	}
	if r.Finish.NodeType != "" {
		l.set(f.Result, call(flow.OpConvertResult, prim.Conversion{Rule: r.ID}, use(f.Result)))
	}
}

// scopeEnd returns the value of the scope of a rule whose body has the shape sh: the value of the body
// where the shape needs nothing else, the tuple of its one element or of none, and otherwise the
// general value of a scope, which reads the elements of the body's node.
func (l *lowerer) scopeEnd(sh core.Shape) code.Expr {
	f := l.at
	if sh.Tuple && !sh.Elems {
		kids := l.decl("k", prim.TypeVals)
		if sh.K != 1 {
			l.set(kids, call(flow.OpNewVals, prim.Room(0)))
		} else {
			l.set(kids, call(flow.OpNewVals, prim.Room(1)))
			l.emit(code.Assign(kids, call(flow.OpAppend, prim.Spread(false), use(kids), use(f.Body))))
		}
		return l.branch(false, true, use(f.Start), use(kids))
	}
	return scopeValue(sh, true, use(f.Body), use(f.Start))
}

// scopeValue returns the value of a scope whose body has the shape sh and the value body, matched from start:
// body itself where the shape needs nothing else, so that no backend evaluates the shape at run time.
func scopeValue(sh core.Shape, own bool, body, start code.Expr) code.Expr {
	if sh.ScopePasses() {
		return body
	}
	return call(flow.OpScopeValue, shape(sh, own), body, start)
}

// finishAction evaluates the action of the rule r in a rule end and makes its result the value of the
// rule, by what the form of the action expression says of the result (actionResultOf).
func (l *lowerer) finishAction(r *core.Rule) {
	f, action := l.at, r.Finish.Action
	read := map[int]bool{}
	core.WalkActionExpr(action, func(t core.ActionExpr) {
		if s, ok := t.(*core.SlotRef); ok {
			read[s.Slot] = true
		}
	})
	args := []code.Expr{use(f.Ctx)}
	for i := range r.Scope {
		if !read[i] {
			args = append(args, null())
			continue
		}
		x := l.decl("x", prim.TypeValue)
		l.set(x, call(flow.OpFrameVal, prim.Slot(i), use(f.Captures)))
		args = append(args, use(x))
	}
	l.set(f.Ctx, call(flow.OpUseCtx, nil, use(f.Start)))
	eval := call(flow.OpEval, prim.Action{Action: l.sites.OfRule(r.ID), Capture: prim.Capture{Names: core.SlotNames(r.Scope)}}, args...)
	// The evaluation is an operand of the operation that finishes its result, which may not be a node.
	res := actionResultOf(action, l.tab.records(l.sites.OfRule(r.ID)))
	switch res.form {
	case resultMade:
		l.set(f.Result, call(flow.OpFinishMade, nil, eval, use(f.Start)))
	case resultScalar:
		l.set(f.Result, call(flow.OpBox, nil, eval, use(f.Start)))
	case resultRead:
		l.set(f.Result, call(flow.OpFinishRead, nil, eval, use(f.Start)))
	default:
		l.set(f.Result, call(flow.OpCtxFinish, nil, use(f.Ctx), eval))
		return // it forgets the values that the action made
	}
	if res.records {
		l.emit(do(flow.OpDropCreated, nil, use(f.Ctx)))
	}
}

// resultForm is what the form of an action expression says of its result.
type resultForm uint8

const (
	// resultAny: only the run time can tell whether the result is a struct that the action made.
	resultAny resultForm = iota
	// resultMade: the struct of the literal that is the action.
	resultMade
	// resultRead: a list or tuple that the action made, which it does not record as made, or whatever an
	// action that records nothing returns.
	resultRead
	// resultScalar: an int, a string or a bool.
	resultScalar
)

// actionResult is the form of the result of an action, and whether the action records structs that it
// makes besides its result (the values made of flow.dropCreated).
type actionResult struct {
	form    resultForm
	records bool
}

// actionResultOf returns the form of the result of the action expression t, where records says whether
// its evaluation may record a value that it makes besides a struct that is its result
// (tables.records). A struct that the action makes is its result as the literal that is the action, or
// is recorded, so only an action that records may return a recorded struct.
func actionResultOf(t core.ActionExpr, records bool) actionResult {
	if n, ok := t.(*core.New); ok && n.Final {
		return actionResult{resultMade, records}
	}
	if scalar(t) {
		return actionResult{resultScalar, records}
	}
	switch t := t.(type) {
	case *core.Tuple:
		return actionResult{resultRead, records}
	case *core.Builtin:
		switch t.Func {
		case "list", "concat", "map", "filter":
			return actionResult{resultRead, records}
		}
	}
	if !records {
		return actionResult{resultRead, false}
	}
	return actionResult{resultAny, true}
}

// scalar reports whether the value of the action expression t is an int, a string or a bool, whatever
// its operands are.
func scalar(t core.ActionExpr) bool {
	switch t := t.(type) {
	case *core.Const:
		return t.Value != nil
	case *core.Builtin:
		return t.Func == "len" || t.Func == "text"
	case *core.Unary:
		return t.Op == "!"
	case *core.Binary:
		switch t.Op {
		case "==", "!=", "<", "<=", ">", ">=", "&&", "||":
			return true
		}
	}
	return false
}
