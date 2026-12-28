package complexity

import (
	"syntaxir.dev/sxir/internal/ir/core"
)

// Values that hold one another. The size of a value that copies the value of a call on a
// recursion with its rule adds up over the levels of the recursion (condition 4 of
// spec/runtime/parsing.md), but it doubles over them only where the values hold one another: the
// value of the rule holds the copy, and the value of the call holds the value of the rule in turn,
// as values rather than as the text of the input that they match. A value **holds** the value of a
// call when it is that value, passes it on, or builds a string or a list from it by `+`, `text`,
// `concat`, `filter`, `map` or a fold, measured as the copying operations measure their operands:
// the characters of a string or the elements of a list.

// feeds reports whether the value of callee, measured in mode, holds the value of rule, directly
// or through the values of other rules that it holds, so that a value of rule that holds the value
// of a call of callee holds its own value of the level inside it. A call of rule itself does.
func (k *classifier) feeds(callee string, mode sizeMode, rule string) bool {
	if callee == rule {
		return true
	}
	key := feedKey{callee, rule, mode}
	if v, ok := k.feedsMemo[key]; ok {
		return v
	}
	seen := map[sizeKey]bool{}
	var visit func(x sizeKey) bool
	visit = func(x sizeKey) bool {
		if seen[x] {
			return false
		}
		seen[x] = true
		for _, y := range k.heldBy(x) {
			if y.rule == rule || visit(y) {
				return true
			}
		}
		return false
	}
	v := visit(sizeKey{callee, mode})
	k.feedsMemo[key] = v
	return v
}

type feedKey struct {
	callee, rule string
	mode         sizeMode
}

// heldBy returns the values of calls on a recursion with the rule of x that its value holds,
// computed once for each rule and mode.
func (k *classifier) heldBy(x sizeKey) []sizeKey {
	if v, ok := k.heldMemo[x]; ok {
		return v
	}
	k.control.Poll()
	// The bindings of the variables that are read here are followed afresh, as in includes.
	reading := k.readingVars
	k.readingVars = nil
	defer func() { k.readingVars = reading }()
	r := k.byName[x.rule]
	var out []sizeKey
	tc := actionCtx{rule: x.rule}
	switch {
	case r == nil:
	case isOperators(r.Body):
		for _, l := range valueLines(r.Body.(*core.OperatorsRule)) {
			if l.Action != nil {
				out = append(out, k.heldCalls(l.Action, tc, x.mode)...)
			}
		}
	case k.ruleAction(x.rule) != nil:
		out = k.heldCalls(k.ruleAction(x.rule), tc, x.mode)
	default:
		out = k.heldExprCalls(k.ruleBody(x.rule), tc, x.mode)
	}
	k.heldMemo[x] = out
	return out
}

// heldCalls returns the values of calls on a recursion with the rule of tc that the value of t,
// measured in mode, holds.
func (k *classifier) heldCalls(t core.ActionExpr, tc actionCtx, mode sizeMode) []sizeKey {
	if name, param, ok := capRef(t); ok {
		if p, ok := tc.params[name]; ok && (param || tc.lambda) {
			var out []sizeKey
			for _, e := range p.elems {
				out = append(out, k.heldExprCalls(e, tc, mode)...)
			}
			if p.elems == nil {
				out = p.calls
			}
			return out
		}
		exprs := k.captured(tc.rule, name)
		if len(exprs) == 0 && isOperators(k.byName[tc.rule].Body) {
			// An operand of an Operators Rule is a value of the rule itself.
			return []sizeKey{{tc.rule, mode}}
		}
		var out []sizeKey
		for _, e := range exprs {
			out = append(out, k.heldExprCalls(e, tc, mode)...)
		}
		return out
	}
	switch t := t.(type) {
	case *core.Cast:
		return k.heldCalls(t.X, tc, mode)
	case *core.Convert:
		if convertSizeOn {
			return k.heldCalls(t.X, tc, mode)
		}
	case *core.VarRef:
		var out []sizeKey
		k.eachBinding(t.Name, tc, func(b varBind) {
			out = append(out, k.heldCalls(b.n.Action, actionCtx{rule: b.rule}, mode)...)
		})
		return out
	case *core.New:
		if mode != partSize {
			return nil
		}
		var out []sizeKey
		for _, f := range t.Fields {
			out = append(out, k.heldCalls(f.Value, tc, partSize)...)
		}
		return out
	case *core.Tuple:
		if mode != partSize {
			return nil
		}
		var out []sizeKey
		for _, x := range t.Elems {
			out = append(out, k.heldCalls(x, tc, partSize)...)
		}
		return out
	case *core.Member:
		exprs, _, ok := k.actionExprs(t, tc)
		if !ok {
			if x := projected(t); x != nil {
				return k.heldCalls(x, tc, mode)
			}
			return k.heldCalls(t.X, tc, partSize)
		}
		var out []sizeKey
		for _, e := range exprs {
			out = append(out, k.heldExprCalls(e, tc, mode)...)
		}
		return out
	case *core.Binary:
		if t.Op == "[]" {
			if x := projected(t); x != nil {
				return k.heldCalls(x, tc, mode)
			}
			return k.heldCalls(t.L, tc, partSize)
		}
		if t.Op == "+" && !k.isInt(t.L, tc) && !k.isInt(t.R, tc) {
			return append(k.heldCalls(t.L, tc, textSize), k.heldCalls(t.R, tc, textSize)...)
		}
	case *core.Builtin:
		var out []sizeKey
		switch t.Func {
		case "text":
			for _, a := range t.Args {
				out = append(out, k.heldCalls(a, tc, textSize)...)
			}
		case "list":
			if mode == partSize {
				for _, a := range t.Args {
					out = append(out, k.heldCalls(a, tc, partSize)...)
				}
			}
		case "concat":
			if mode != partSize {
				mode = listSize
			}
			for _, a := range t.Args {
				out = append(out, k.heldCalls(a, tc, mode)...)
			}
		case "map", "filter":
			// The elements of the list, or as many values of the lambda.
			if len(t.Args) > 0 && (mode == listSize || mode == partSize && t.Func == "filter") {
				out = k.heldCalls(t.Args[0], tc, mode)
			}
			if lam, ok := lambdaArg(t, 1); ok && mode == partSize && t.Func == "map" {
				out = k.heldCalls(lam.Body, k.heldLambdaCtx(t, lam, tc), partSize)
			}
		case "foldl", "foldr":
			if len(t.Args) > 0 {
				out = k.heldCalls(t.Args[0], tc, mode)
			}
			if lam, ok := lambdaArg(t, 2); ok {
				out = append(out, k.heldCalls(lam.Body, k.heldLambdaCtx(t, lam, tc), mode)...)
			}
		}
		return out
	}
	return nil
}

// heldLambdaCtx returns the context of the body of the lambda lam of the call of map or a fold: the
// parameter for the element of the list stands for the expressions whose values the elements are,
// and the accumulator for nothing, since the fold holds its initial value and the values of the
// lambda.
func (k *classifier) heldLambdaCtx(call *core.Builtin, lam *core.Lambda, tc actionCtx) actionCtx {
	params := map[string]param{}
	for n, p := range tc.params {
		params[n] = p
	}
	fold := call.Func != "map"
	list := 0
	if fold {
		list = 1
	}
	e := param{lam: lam}
	if len(call.Args) > list {
		e.elems = k.elemExprs(call.Args[list], tc)
		if e.elems == nil {
			e.calls = k.heldCalls(call.Args[list], tc, partSize)
		}
	}
	for j, n := range lam.Params {
		if fold && j == 0 {
			params[n] = param{acc: true, lam: lam}
		} else {
			params[n] = e
		}
	}
	tc.params, tc.lambda = params, true
	return tc
}

// heldExprCalls returns the values of calls on a recursion with the rule of tc that the value of a
// match of n, measured in mode, holds: a call passes its value on through choices and options. The
// node of a sequence holds the text of the input that it matches, which does not grow with the
// values of its calls.
func (k *classifier) heldExprCalls(n core.Node, tc actionCtx, mode sizeMode) []sizeKey {
	if mode == partSize {
		// The parts of the node of a sequence or a repetition are the values of the calls in it.
		var out []sizeKey
		walkNodes(n, func(x core.Node) {
			if name, ok := k.calledRule(x); ok && k.byName[name] != nil && k.onRecursion(tc.rule, name) {
				out = append(out, sizeKey{name, partSize})
			}
		})
		return out
	}
	switch x := n.(type) {
	case *core.Capture:
		return k.heldExprCalls(x.Body, tc, mode)
	case *core.Text:
		return k.heldExprCalls(x.Body, tc, mode)
	case *core.Opt:
		return k.heldExprCalls(x.Body, tc, mode)
	case *core.Choice:
		var out []sizeKey
		for _, alt := range x.Alts {
			out = append(out, k.heldExprCalls(alt.Body, tc, mode)...)
		}
		return out
	}
	if name, ok := k.calledRule(n); ok && k.byName[name] != nil && k.onRecursion(tc.rule, name) {
		return []sizeKey{{name, mode}}
	}
	return nil
}
