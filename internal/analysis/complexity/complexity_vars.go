package complexity

import "syntaxir.dev/sxir/internal/ir/core"

// Values of variables. A read of a variable reads what the bindings that can reach it bind, and
// this file and eachBinding are the only places that turn the one into the other:
//
//   - varSize gives the calls whose values it holds and what its size depends on,
//   - varReads the same for a part of the value,
//   - varShape the size degrees,
//   - varHolds whether it can hold the value of a call on a recursion, and
//   - levelVars the size degree that it adds on each level of a recursion.
//
// A walk over action expressions that looks at captures asks one of them at a core.VarRef.

// eachBinding calls f with each binding of the variable v that can reach a read of it in the rule
// of tc, unless a read of v is being followed.
func (k *classifier) eachBinding(v string, tc actionCtx, f func(b varBind)) {
	if !varReadsOn || k.readingVars[v] {
		return
	}
	if k.readingVars == nil {
		k.readingVars = map[string]bool{}
	}
	k.readingVars[v] = true
	defer delete(k.readingVars, v)
	for _, b := range k.varBinds(v) {
		if from, to := k.holder(b.rule), k.holder(tc.rule); from != to && !k.reachable(from)[to] && !k.reachable(b.rule)[tc.rule] {
			continue
		}
		f(b)
	}
}

// afresh runs f, whose result is kept, outside the reads of variables in progress.
func (k *classifier) afresh(f func()) {
	reading := k.readingVars
	k.readingVars = nil
	defer func() { k.readingVars = reading }()
	f()
}

// varSize describes the size of the value that a read of the variable v in the rule of tc holds:
// that of the values that the bindings which can reach the read bind.
func (k *classifier) varSize(v string, tc actionCtx, mode sizeMode) content {
	c := content{vars: true}
	k.eachBinding(v, tc, func(b varBind) {
		d := k.sizeOf(b.n.Action, actionCtx{rule: b.rule}, mode)
		if tc.pred == core.Node(b.n) && !k.inRepetition(b.n, b.rule) {
			// A binding outside a repetition binds once for each match of its rule, so what it reads of
			// its variable holds no value of a call of this match that it bound itself.
			d.held = nil
		}
		c.add(d)
	})
	return c
}

// varReads returns the reads of partReads for the variable v.
func (k *classifier) varReads(v string, tc actionCtx, covered bool) heldReads {
	var out heldReads
	k.eachBinding(v, tc, func(b varBind) {
		out = out.join(k.partReads(b.n.Action, actionCtx{rule: b.rule}, covered))
	})
	return out
}

// varShape bounds the value of the variable v read in the rule of tc. A variable whose value can
// depend on its own earlier value has no size that the classifier knows.
func (k *classifier) varShape(v string, tc actionCtx) growthShape {
	if !varReadsOn {
		return ownShape
	}
	if k.varType[v] == "int" || k.varType[v] == "bool" {
		return growthShape{}
	}
	if k.varGrows(v) {
		return unknownShape
	}
	out := growthShape{S: lin{}, N: lin{}}
	// The variables that the bindings read do not lead back to v.
	k.afresh(func() {
		k.eachBinding(v, tc, func(b varBind) {
			out = out.join(k.valueShape(b.n.Action, actionCtx{rule: b.rule}))
		})
	})
	return out
}

// varGrows reports whether the value of the variable v can depend on an earlier value of v,
// through any chain of bindings, captures and rules.
func (k *classifier) varGrows(v string) bool {
	if g, ok := k.growingVars[v]; ok {
		return g
	}
	seen := map[string]bool{}
	var visit func(x string)
	visit = func(x string) {
		for _, b := range k.varBinds(x) {
			for y := range k.actionVars(b.n.Action, b.rule) {
				if !seen[y] {
					seen[y] = true
					visit(y)
				}
			}
		}
	}
	visit(v)
	if k.growingVars == nil {
		k.growingVars = map[string]bool{}
	}
	k.growingVars[v] = seen[v]
	return seen[v]
}

// varHolds reports whether the variable v read in the rule from can hold the value of a call on a
// recursion with rule.
func (k *classifier) varHolds(v, from, rule string) bool {
	found := false
	follow := func() {
		k.eachBinding(v, actionCtx{rule: from}, func(b varBind) {
			found = found || k.holdsCall(b.n.Action, b.rule, rule)
		})
	}
	k.varHolding++
	defer func() { k.varHolding-- }()
	if k.varHolding == 1 {
		k.afresh(follow)
	} else {
		follow()
	}
	return found
}

// holdsCall reports whether t in the rule from reads a capture or a variable that can hold the
// value of a call on a recursion with rule.
func (k *classifier) holdsCall(t core.ActionExpr, from, rule string) bool {
	found := false
	core.WalkActionExpr(t, func(x core.ActionExpr) {
		if found {
			return
		}
		if v, ok := x.(*core.VarRef); ok {
			found = k.varHolds(v.Name, from, rule)
			return
		}
		name, param, ok := capRef(x)
		if !ok || param {
			return
		}
		exprs := k.captured(from, name)
		if len(exprs) == 0 {
			// The operand values of an Operators Rule are values of the rule itself.
			found = k.onRecursion(rule, from)
			return
		}
		for _, e := range exprs {
			walkNodes(e, func(n core.Node) {
				callee, isCall := k.calledRule(n)
				found = found || isCall && k.byName[callee] != nil && k.onRecursion(rule, callee)
			})
			found = found || k.calleeVarHolds(e, rule)
		}
	})
	return found
}

// calleeVarHolds reports whether a rule that n calls outside the recursion with rule can return a
// variable that holds the value of a call on that recursion.
func (k *classifier) calleeVarHolds(n core.Node, rule string) bool {
	found := false
	k.calleeVars(n, rule, func(v, callee string) { found = found || k.varHolds(v, callee, rule) })
	return found
}

// calleeVars calls f with each variable that the value of a rule that n calls outside the recursion
// with rule can hold, and with that rule.
func (k *classifier) calleeVars(n core.Node, rule string, f func(v, callee string)) {
	walkNodes(n, func(x core.Node) {
		callee, isCall := k.calledRule(x)
		if !isCall || k.byName[callee] == nil || k.onRecursion(rule, callee) {
			return
		}
		for _, v := range k.vars[callee] {
			if k.heldVar(v) {
				f(v, callee)
			}
		}
	})
}

// levelVars returns the largest size degree of the values from outside a level of the recursion
// with rule that t, in the rule from, reads through variables: such a value is no part of the input
// of the level, so each level that adds it adds its whole size. The values of calls on the recursion
// that a variable holds count as reads of these calls instead.
func (k *classifier) levelVars(t core.ActionExpr, from, rule string) int {
	d := 0
	read := func(v, from string) {
		k.eachBinding(v, actionCtx{rule: from}, func(b varBind) {
			if k.holdsCall(b.n.Action, b.rule, rule) {
				d = max(d, k.levelVars(b.n.Action, b.rule, rule))
			} else {
				d = max(d, shapeDegs(k.valueShape(b.n.Action, actionCtx{rule: b.rule}))[0])
			}
		})
	}
	core.WalkActionExpr(t, func(x core.ActionExpr) {
		if v, ok := x.(*core.VarRef); ok {
			read(v.Name, from)
			return
		}
		if name, param, ok := capRef(x); ok && !param {
			for _, e := range k.captured(from, name) {
				k.calleeVars(e, rule, read)
			}
		}
	})
	return d
}

// repeated reports whether a read of t, a capture, a variable or a parameter, or a part of one, is
// made once for each element of a list that is not bounded: it is inside the lambda over that list
// and reads a value from outside it.
func repeated(t core.ActionExpr, tc actionCtx) bool {
	for {
		if name, param, ok := capRef(t); ok {
			if p, ok := tc.params[name]; ok && (param || tc.lambda) {
				return p.outside
			}
			return tc.repeat
		}
		switch x := t.(type) {
		case *core.VarRef:
			return tc.repeat
		case *core.Member:
			t = x.X
		case *core.Cast:
			t = x.X
		case *core.Convert:
			t = x.X
		case *core.Binary:
			if x.Op != "[]" {
				return false
			}
			t = x.L
		default:
			return false
		}
	}
}

// eachTime returns the reads h of t, twice when t is read once for each element of a list: the
// values of the elements hold the value of a call as often.
func (h heldReads) eachTime(t core.ActionExpr, tc actionCtx) heldReads {
	if len(h) == 0 || !repeated(t, tc) {
		return h
	}
	return h.plus(h).atMostTwo()
}
