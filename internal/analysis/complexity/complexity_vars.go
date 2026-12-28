package complexity

import (
	"maps"
	"slices"

	"syntaxir.dev/sxir/internal/ir/core"
)

// Names. An action expression reads captures, the operand values of an Operators Rule, variables
// and the parameters of lambdas. What the value of a name can hold is found in one way:
//
//   - A capture holds the values of the calls in it, and what the variables that the rules of these
//     calls read hold: readsOf, coveredBy and calleeSize. An operand value is described by
//     operandValue.
//   - A variable holds what the bindings that can reach the read bind: eachBinding, and varSize,
//     varReads, varShape and varHolds on it.
//   - A parameter holds what the elements of the list that its lambda is over hold, and the first
//     parameter of a fold what the initial value and the values of the lambda hold: the param that
//     lambdaCtx puts into the context.
//
// Each gives the calls on a recursion that the value holds with their counts, and its size degree. A
// walk over action expressions does not look into a name in any other way.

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
	bound := tc.action && k.boundIn(v, tc.rule)
	for _, b := range k.varBinds(v) {
		if bound && k.holder(b.rule) != k.holder(tc.rule) {
			continue
		}
		if from, to := k.holder(b.rule), k.holder(tc.rule); from != to && !k.reachable(from)[to] && !k.reachable(b.rule)[tc.rule] {
			continue
		}
		f(b)
	}
}

// boundIn reports whether each match of rule binds v before it evaluates the action of the rule: a
// binding of v is an element of the sequence that is its body. The action then reads what this
// match bound, and no value that a caller bound.
func (k *classifier) boundIn(v, rule string) bool {
	seq, ok := k.ruleBody(rule).(*core.Seq)
	return ok && slices.ContainsFunc(core.Children(seq), func(n core.Node) bool {
		b, ok := n.(*core.BindNode)
		return ok && b.Var == v
	})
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
		d := k.sizeOf(b.n.Action, actionCtx{rule: b.rule, reader: tc.readBy()}, mode)
		if tc.pred == core.Node(b.n) && !k.inRepetition(b.n, b.rule) {
			// A binding outside a repetition binds once for each match of its rule, so what it reads of
			// its variable holds no value of a call of this match that it bound itself.
			d.held = nil
		}
		d.free = max(d.free, k.freeDegree(b, tc))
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

// freeDegree returns the size degree of the value that b binds as a value from outside the level of
// the recursion that the read in tc is on, or 0 when it is not one: the value of a call on that
// recursion, which counts as a read of the call, or a part of the input of the match that reads it.
func (k *classifier) freeDegree(b varBind, tc actionCtx) int {
	reader := tc.readBy()
	if (!k.recursive[reader] || k.scc[reader] == k.scc[b.rule]) && k.holdsCall(b.n.Action, b.rule, b.rule) {
		return 0
	}
	if tc.action && b.rule == tc.rule && k.boundIn(b.n.Var, tc.rule) && k.ownAction(b.n.Action, b.rule, k.ownRules()) {
		return 0
	}
	return shapeDegs(k.varValueShape(b))[0]
}

// readBy returns the rule whose value the expression of tc goes into: tc.rule, or, for the value
// of a variable, the rule that reads the variable.
func (tc actionCtx) readBy() string {
	if tc.reader != "" {
		return tc.reader
	}
	return tc.rule
}

// varValueShape bounds the value that b binds.
func (k *classifier) varValueShape(b varBind) growthShape {
	out := growthShape{}
	k.afresh(func() { out = k.valueShape(b.n.Action, actionCtx{rule: b.rule}) })
	return out
}

// varShape bounds the value of the variable v read in the rule of tc.
func (k *classifier) varShape(v string, tc actionCtx) growthShape {
	if !varReadsOn {
		return ownShape
	}
	if k.varType[v] == "int" || k.varType[v] == "bool" {
		return growthShape{}
	}
	if k.varGrows(v) {
		return k.grownShape(v)
	}
	out := growthShape{S: lin{}, N: lin{}}
	// The variables that the bindings read do not lead back to v.
	k.afresh(func() {
		k.eachBinding(v, tc, func(b varBind) { out = out.join(k.varValueShape(b)) })
	})
	return out
}

// boundVars returns the variables that the value of v can depend on, through any chain of bindings,
// captures and rules. v is one of them when its value can depend on its own earlier value.
func (k *classifier) boundVars(v string) map[string]bool {
	if s, ok := k.varDeps[v]; ok {
		return s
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
	if k.varDeps == nil {
		k.varDeps = map[string]map[string]bool{}
	}
	k.varDeps[v] = seen
	return seen
}

// varGrows reports whether the value of the variable v can depend on an earlier value of v.
func (k *classifier) varGrows(v string) bool { return k.boundVars(v)[v] }

// grownShape bounds the value of a variable v that depends on its own earlier value. The bindings
// of the variables on a cycle with v run in some order, each at most a constant times n + 1 times
// in a row, since every repetition and recursion consumes input. When each of them holds at most
// one value of these variables, once, a value grows by at most what one binding adds each time, so
// it has one degree more than that; and when the bindings on the cycle only pass such a value on, it
// is one of the values that they started from. A binding in a positive lookahead stays after it, where
// the input that the lookahead consumed is consumed again, so it can run more often. Any other
// variable has no size that the classifier knows.
func (k *classifier) grownShape(v string) growthShape {
	if s, ok := k.grownShapes[v]; ok {
		return s
	}
	cycle := map[string]bool{}
	for x := range k.boundVars(v) {
		if k.boundVars(x)[v] {
			cycle[x] = true
		}
	}
	const many = 2
	source, added := 0, -1 // the degrees of the values that start and that add to one, -1 for none
	// uses returns how often t holds the value of a variable of the cycle, and the largest degree of
	// the other values that it holds, or -1.
	var uses func(t core.ActionExpr, rule string) (n, d int)
	uses = func(t core.ActionExpr, rule string) (n, d int) {
		reads := false
		for x := range k.actionVars(t, rule) {
			reads = reads || cycle[x]
		}
		if !reads {
			d = unknownDeg
			k.afresh(func() { d = maxDeg(shapeDegs(k.valueShape(t, actionCtx{rule: rule}))) })
			return 0, d
		}
		var parts []core.ActionExpr
		d = -1
		switch t := t.(type) {
		case *core.VarRef:
			return 1, -1
		case *core.Cast:
			return uses(t.X, rule)
		case *core.Binary:
			if t.Op != "+" {
				return many, -1
			}
			parts = []core.ActionExpr{t.L, t.R}
		case *core.Builtin:
			if t.Func != "concat" && t.Func != "list" {
				return many, -1
			}
			parts, d = t.Args, 0
		default:
			return many, -1
		}
		for _, x := range parts {
			xn, xd := uses(x, rule)
			n, d = n+xn, max(d, xd)
		}
		return n, d
	}
	out := unknownShape
	known := true
	for x := range cycle {
		for _, b := range k.varBinds(x) {
			n, d := uses(b.n.Action, b.rule)
			switch {
			case n >= many || n > 0 && inLookahead(b.n, k.ruleBody(b.rule)):
				known = false
			case n == 1:
				added = max(added, d)
			default:
				source = max(source, d)
			}
		}
	}
	if known {
		d := source
		if added >= 0 {
			d = max(d, addDeg(added, 1))
		}
		out = degShape([3]int{d, d, d})
	}
	if k.grownShapes == nil {
		k.grownShapes = map[string]growthShape{}
	}
	k.grownShapes[v] = out
	return out
}

// inLookahead reports whether n is in a positive lookahead in body.
func inLookahead(n, body core.Node) bool {
	found := false
	walkNodes(body, func(x core.Node) {
		if l, ok := x.(*core.Look); ok && !l.Neg {
			walkNodes(l.Body, func(y core.Node) { found = found || y == n })
		}
	})
	return found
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

// calleeSize describes what the value of a rule that n calls holds of the variables that the rule
// and those that it calls read, but for the calls, which readsOf and coveredBy count.
func (k *classifier) calleeSize(n core.Node, tc actionCtx, mode sizeMode) content {
	var c content
	callee, isCall := k.calledRule(n)
	if !isCall || k.byName[callee] == nil {
		return c
	}
	for _, v := range k.vars[callee] {
		d := k.varSize(v, actionCtx{rule: callee, reader: tc.readBy()}, mode)
		d.vars, d.unbounded, d.held, d.reads = false, false, nil, nil
		switch {
		case !k.heldVar(v):
			d.free = 0
		case k.onRecursion(tc.readBy(), callee):
			d.free = k.handedOn(v, callee, tc.readBy())
		}
		c.add(d)
	}
	return c
}

// handedOn returns the size degree that the values of v from outside a level add on each level of the
// recursion with callee, where a rule that callee calls gives such a value on without a copy. It is 0
// only when no value of a rule of the recursion reads more than one call on the recursion, or v
// together with such a call: then a value of the recursion holds v from one match only, but for what
// copies add, which counts at the copy.
func (k *classifier) handedOn(v, callee, reader string) int {
	repeats := false
	for _, r := range k.rules {
		if k.scc[r.Name] == k.scc[callee] {
			repeats = repeats || k.readCalls(r.Name) > 1 || k.readsWithCall(v, r.Name)
		}
	}
	if !repeats {
		return 0
	}
	d := 0
	read := func(tc actionCtx) {
		tc.reader = reader
		k.eachBinding(v, tc, func(b varBind) { d = max(d, k.freeDegree(b, tc)) })
	}
	for _, r := range k.rules {
		if r.Name != callee && !k.reachable(callee)[r.Name] {
			continue
		}
		if isOperators(r.Body) {
			read(actionCtx{rule: r.Name})
		} else if readsVar(k.ruleAction(r.Name), v) {
			read(actionCtx{rule: r.Name, action: true})
		}
		walkNodes(k.ruleBody(r.Name), func(n core.Node) {
			if b, ok := n.(*core.BindNode); ok && readsVar(b.Action, v) {
				read(actionCtx{rule: r.Name})
			}
		})
	}
	return d
}

// readsWithCall reports whether one value of rule can read v, itself or through other variables or
// rules outside the recursion with rule, and a call on that recursion. The alternatives of a rule
// without an action give different values.
func (k *classifier) readsWithCall(v, rule string) bool {
	holds := func(x string) bool { return x == v || k.boundVars(x)[v] }
	calls := func(n core.Node) bool {
		found := false
		walkNodes(n, func(x core.Node) {
			callee, isCall := k.calledRule(x)
			found = found || isCall && k.byName[callee] != nil && !k.onRecursion(rule, callee) &&
				slices.ContainsFunc(k.vars[callee], holds)
		})
		return found
	}
	if action := k.ruleAction(rule); action != nil {
		found := false
		core.WalkActionExpr(action, func(x core.ActionExpr) {
			if r, ok := x.(*core.VarRef); ok {
				found = found || holds(r.Name)
			} else if name, param, ok := capRef(x); ok && !param {
				found = found || slices.ContainsFunc(k.captured(rule, name), calls)
			}
		})
		return found && k.readCalls(rule) > 0
	}
	body := k.ruleBody(rule)
	if c, ok := body.(*core.Choice); ok {
		return slices.ContainsFunc(c.Alts, func(alt *core.Alt) bool {
			return k.recursiveCalls(alt.Body, rule) > 0 && calls(alt.Body)
		})
	}
	return k.recursiveCalls(body, rule) > 0 && calls(body)
}

// readCalls returns how many calls on the recursion with rule the value of a match of rule can read,
// with 2 for more, and for what a variable holds.
func (k *classifier) readCalls(rule string) int {
	action := k.ruleAction(rule)
	if body := k.ruleBody(rule); action == nil || isOperators(body) {
		return k.recursiveCalls(body, rule)
	}
	calls := 0
	seen := map[string]bool{}
	core.WalkActionExpr(action, func(x core.ActionExpr) {
		if v, ok := x.(*core.VarRef); ok && k.varHolds(v.Name, rule, rule) {
			calls = 2
		}
		name, param, ok := capRef(x)
		if !ok || param || seen[name] {
			return
		}
		seen[name] = true
		exprs := k.captured(rule, name)
		if len(exprs) == 0 {
			calls = 2
		}
		most := 0
		for _, e := range exprs {
			most += k.recursiveCalls(e, rule)
			if k.calleeVarHolds(e, rule) {
				most = 2
			}
		}
		calls += most
	})
	return min(calls, 2)
}

// recursiveCalls returns how many calls on the recursion with rule one match of n can have, with 2
// for more.
func (k *classifier) recursiveCalls(n core.Node, rule string) int {
	if isOperators(n) {
		return 2
	}
	if callee, isCall := k.calledRule(n); isCall && k.byName[callee] != nil && k.onRecursion(rule, callee) {
		return 1
	}
	most := 0
	if c, isChoice := n.(*core.Choice); isChoice {
		for _, alt := range c.Alts {
			most = max(most, k.recursiveCalls(alt.Body, rule))
		}
		return most
	}
	for _, x := range core.Children(n) {
		most += k.recursiveCalls(x, rule)
	}
	if r, isRep := n.(*core.Repeat); isRep && r.Max != 1 {
		most *= 2
	}
	return min(most, 2)
}

// readsVar reports whether t reads the variable v.
func readsVar(t core.ActionExpr, v string) bool {
	found := false
	core.WalkActionExpr(t, func(x core.ActionExpr) {
		r, ok := x.(*core.VarRef)
		found = found || ok && r.Name == v
	})
	return found
}

// calleeReads returns the reads that the value of the call n in the rule of tc makes through the
// variables that its rule and those that it calls read. The value of a match does not hold itself,
// and only in a repetition can it hold that of an earlier match of the same call.
func (k *classifier) calleeReads(n core.Node, tc actionCtx, covered bool) heldReads {
	callee, isCall := k.calledRule(n)
	if !isCall || k.byName[callee] == nil {
		return nil
	}
	var out heldReads
	for _, v := range k.vars[callee] {
		if k.heldVar(v) {
			out = out.plus(k.varReads(v, actionCtx{rule: callee}, covered))
		}
	}
	if len(out) > 0 && !k.inRepetition(n, tc.rule) {
		out = maps.Clone(out)
		maps.DeleteFunc(out, func(key heldKey, _ heldRead) bool { return key.call == n })
	}
	return out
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
