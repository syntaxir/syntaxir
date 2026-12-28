package complexity

import (
	"maps"
	"slices"

	"syntaxir.dev/sxir/internal/ir/core"
)

// --- Re-entry into a growth ---

// A continuation of an alternative of a rule of a left-recursion cycle can reach, before it
// examines input, a left call of a leader of the cycle, as the last alternative a does in
// c = "(" c ")" "y" / "(" c ")" "z" / a with a = c "+" / "n". That call examines nothing that the
// alternative examined.
//
//   - While a growth of the cycle is in progress at the position, the call reads the growing
//     result there and makes no further call.
//   - Otherwise the memo answers it after the growth at the position has ended, or it starts that
//     growth, which happens once for each position and whose steps are counted as the steps of
//     any growth. Each step evaluates the bodies of the cycle at the position again, the
//     alternative included; when every scanning source evaluated at a position that is the same
//     in each step lies inside a memoized call, the steps after the first answer those calls from
//     the memo.
//   - In a cycle with more than one leader, the call can be one of a leader whose growth is not
//     in progress at the position while the growth of another is. It reads no growing result: it
//     starts a growth of its leader there, in each step of the growth around it. The
//     alternatives of that leader that are not growing examine what the alternative examined,
//     one that matches gives a seed after the alternative failed, and the steps of that growth
//     go on over the input from it. Such a call is a scanning source like any call that grows a
//     leader, so the path does not re-enter the cycle there; only a left call of the leader whose
//     alternative the unit is ends a path. For a unit of a leader, the path goes on through the
//     alternatives of the other leader (otherLeaderSeeds): those that reach a left call of the
//     leader of the unit or of the other leader re-enter a growth, and the others are seeds,
//     compared up to the end of the other leader's body.
//
// Such a path is left out of the comparison when the alternative evaluates its scanning sources
// only inside memoized calls, the bodies of the cycle evaluate theirs that way at the positions
// that are the same in each step (fixedMemoized), and what follows the call of the leader
// contains no scanning source, so that it examines again no more than a constant amount of the
// input that the alternative examined, and the alternative takes the same steps when it runs again
// at the position, in the body of its rule called there (readsStart).
//
// The call of the leader examines nothing that the alternative examined only on the paths of the
// bodies of the cycle that reach the alternative again, or a left call of the cycle, at the
// position before they examine input. A path that examines input first, as K X "*" in the leader
// R = "n" / K X "*" of x = "(" x ")" / R "+" with a scanning K, examines the input that the
// alternative examined, and it is the first step of the growth that does: K consumes what the
// alternative consumed, so x is not reached again at the position. Such paths take the place of
// the path that re-enters and are compared with the alternative as any other (reentryPaths).

// withoutReentry returns the continuations of the unit without the paths that re-enter its
// cycle, when the conditions above hold, and the continuations of the unit otherwise.
//
// A continuation all of whose paths re-enter the cycle in this way is left out as a whole: it
// examines nothing that the alternative examined before the call, and what follows the call is
// bounded (restBounded), so there is nothing left to compare. Every path of it is accounted for:
// a path that cannot be followed, re-enters nothing or is followed by a part that is not bounded
// is kept as it is.
func (k *classifier) withoutReentry(u *unit) []contSpec {
	if !reentryOn || u.kind != unitAlt || !k.an.Cyclic[u.rule] || len(u.self) != 1 || len(u.self[0].items) != 1 {
		return u.conts
	}
	cycle := k.an.Cycle[u.rule]
	if !k.fixedMemoized(cycle) || !k.memoOnly(u.self[0].items[0], cycle) || startReadsOn && k.readsStart(u) {
		return u.conts
	}
	// With the leader of the unit as the grower, leftWalk looks through the left calls of the
	// other leaders of a cycle with more than one leader and returns their seeds as paths of
	// first; with the unit as one of a rule that is not a leader, it returns those calls as paths
	// of first, from the call on. Either way they are kept and compared.
	grower := ""
	if k.an.Leaders[u.rule] {
		grower = u.rule
	}
	out := make([]contSpec, 0, len(u.conts))
	var separate []contSpec
	for _, cs := range u.conts {
		var paths []*cont
		for _, p := range cs.paths {
			rests, first, ok := k.leftWalk(p, cycle, grower, grower == "", true)
			if !ok || len(rests) == 0 || !k.restBounded(rests) {
				paths = append(paths, p)
				continue
			}
			paths = append(paths, first...)
			if !reentryPathsOn {
				continue
			}
			examining, ok := k.reentryPaths(u, p, cycle)
			if !ok {
				paths = append(paths, p)
				continue
			}
			// Each path is compared on its own: paths of different bodies do not share the calls
			// with which they begin, while one of them can share its first call with the
			// alternative.
			for _, e := range examining {
				separate = append(separate, contSpec{paths: []*cont{e.path}, what: cs.what, ended: e.ended})
			}
		}
		if len(paths) > 0 {
			cs.paths = paths
			out = append(out, cs)
		}
	}
	return append(out, separate...)
}

// reentryPathsOn makes withoutReentry compare the paths of the bodies of the cycle that examine
// input before they reach the alternative again (reentryPaths) in place of a path that re-enters.
// It is on by default; the variable is a test hook, whose off setting leaves the path out with
// nothing in its place.
var reentryPathsOn = true

// reentryPaths follows the path p of a continuation of the alternative unit u, which re-enters
// the cycle, through the left calls of rules of the cycle and the bodies of the leaders that they
// call, and returns the paths that examine input before they reach the alternative again or a
// left call of the cycle. A path that reaches the alternative of u, or a leader whose body it is
// already in, before it examines input is left out: there the call reads the growing result or
// the alternative runs again at the position, as the steps of the growth count. A path that reaches
// the end of the body of a leader goes on there after every call of the leader, as the next step of
// the growth does after its read of the seed (bodyThen). A path that has examined only what can
// match nothing goes on through the bodies of the rules of the cycle that it calls, with what it
// examined kept, and ends (endNone) where it reaches the alternative again
// or a leader whose body it is already in: where that prefix matches nothing it re-enters at the
// position there, and otherwise what it examined first is what it is compared by. A path that has
// consumed input is kept to its end. It fails when it meets a left call of the cycle that it does
// not follow.
func (k *classifier) reentryPaths(u *unit, p *cont, cycle int) (out []reentryPath, ok bool) {
	ok = true
	again := u.choice.Alts[u.index].Body
	budget := leadBudget
	inCycle := func(n core.Node) bool {
		for _, id := range k.facts.source.Facts.LeftCalls(n, false) {
			if name := k.rules[id].Name; k.an.Cyclic[name] && k.an.Cycle[name] == cycle {
				return true
			}
		}
		return false
	}
	cycleCall := func(n core.Node) (string, bool) {
		name, call := k.calledRule(n)
		return name, call && k.an.Cyclic[name] && k.an.Cycle[name] == cycle && !k.outside[n]
	}
	// seg is a part of a path that visit has passed: its kept items and the end mark of the cont
	// they came from.
	type seg struct {
		items []core.Node
		c     *cont
	}
	emit := func(done []seg, kept []core.Node, at *cont, cut bool) {
		var tail *cont
		if cut {
			tail = &cont{items: kept}
		} else {
			tail = &cont{items: append(kept, at.items...), next: at.next, end: at.end, rule: at.rule, inner: at.inner}
		}
		for i := len(done) - 1; i >= 0; i-- {
			d := done[i]
			tail = &cont{items: d.items, next: tail, end: d.c.end, rule: d.c.rule, inner: d.c.inner}
		}
		out = append(out, reentryPath{tail, cut})
	}
	var visit func(p *cont, done []seg, kept []core.Node, leaders map[string]bool, examined, consumed bool, depth int)
	visit = func(p *cont, done []seg, kept []core.Node, leaders map[string]bool, examined, consumed bool, depth int) {
		for ok {
			k.control.Poll()
			budget--
			if budget < 0 || depth > len(k.rules) {
				ok = false
				return
			}
			if consumed {
				emit(done, kept, p, false)
				return
			}
			if len(p.items) == 0 {
				if p.next == nil {
					emit(done, kept, p, false)
					return
				}
				done = append(slices.Clip(done), seg{kept, p})
				kept = nil
				p = p.next
				continue
			}
			rest := p.rest()
			switch n := p.items[0].(type) {
			case *core.Capture:
				p = rest.then(n.Body)
				continue
			case *core.Drop:
				p = rest.then(n.Body)
				continue
			case *core.Text:
				p = rest.then(n.Body)
				continue
			case *core.Seq:
				p = rest.then(n.Items...)
				continue
			case *core.Choice:
				for _, alt := range n.Alts {
					if alt.Body == again {
						if examined {
							emit(done, kept, nil, true)
						}
						continue
					}
					visit(rest.then(alt.Body), done, slices.Clip(kept), leaders, examined, consumed, depth)
				}
				return
			case *core.Opt:
				visit(rest.then(n.Body), done, slices.Clip(kept), leaders, examined, consumed, depth)
				p = rest
				continue
			}
			n := p.items[0]
			if name, call := cycleCall(n); call {
				if _, plain := k.plainCall(n); !plain {
					ok = false
					return
				}
				if k.an.Leaders[name] {
					if leaders[name] {
						if examined {
							emit(done, kept, nil, true)
						}
						return
					}
					leaders = maps.Clone(leaders)
					leaders[name] = true
				}
				p = k.bodyThen(name, rest)
				depth++
				continue
			}
			if inCycle(n) {
				ok = false
				return
			}
			kept = append(slices.Clip(kept), n)
			if _, mark := k.markedRule(n); mark {
				// An action examines no input at the position.
				p = rest
				continue
			}
			examined = true
			consumed = !k.nullableOf(n)
			p = rest
		}
	}
	visit(p, nil, nil, map[string]bool{}, false, false, 0)
	return out, ok
}

// reentryPath is a path of reentryPaths; ended marks one that ends where it reached the
// alternative again or a leader whose body it was already in (contSpec.ended).
type reentryPath struct {
	path  *cont
	ended bool
}

// reentryOn makes withoutReentry leave out the paths of a continuation that re-enter the cycle
// of the unit. It is on by default; the variable is a test hook, whose off setting compares every
// path of the continuations with the unit.
var reentryOn = true

// fixedMemoized reports whether the bodies of the rules of the cycle evaluate every scanning
// source at a position that is the same in each step of a growth only inside a call that is
// memoized at the call and reads no variable. A position is the same in each step until the body
// has evaluated a left call of a leader of the cycle, which reads the growing result.
func (k *classifier) fixedMemoized(cycle int) bool {
	if v, ok := k.fixed[cycle]; ok {
		return v
	}
	ok := true
	for _, r := range k.rules {
		if ok && k.reach[r.Name] && k.an.Cyclic[r.Name] && k.an.Cycle[r.Name] == cycle {
			k.visitFixed(k.ruleBody(r.Name), cycle, true, &ok)
		}
	}
	if k.fixed == nil {
		k.fixed = map[int]bool{}
	}
	k.fixed[cycle] = ok
	return ok
}

// memoOnly reports whether n evaluates its scanning sources only inside calls that are memoized
// at the call and read no variable, and makes no left call of the cycle.
func (k *classifier) memoOnly(n core.Node, cycle int) bool {
	ok := true
	k.visitFixed(n, cycle, false, &ok)
	return ok
}

// visitFixed clears ok when n evaluates a scanning source outside a call that is memoized at the
// call and reads no variable. With leaders set, a left call of a leader of the cycle ends what it
// checks, and it returns whether n always evaluates one; without it, a left call of the cycle
// clears ok. A right operand (isRightOperand) is checked as the call of its rule it stands for.
func (k *classifier) visitFixed(n core.Node, cycle int, leaders bool, ok *bool) bool {
	k.control.Poll()
	if !*ok {
		return false
	}
	if rule, isCall := k.calledRule(n); isCall {
		if k.an.Cyclic[rule] && k.an.Cycle[rule] == cycle && !k.outside[n] {
			if !leaders {
				*ok = false
				return false
			}
			return k.an.Leaders[rule]
		}
		if (k.srcNodes[n] || k.ruleSrc[rule] != nil) && !(k.memoAt(n) && len(k.vars[rule]) == 0) {
			*ok = false
		}
		return false
	}
	if k.srcNodes[n] {
		*ok = false
		return false
	}
	switch n := n.(type) {
	case *core.Seq:
		for _, it := range n.Items {
			if k.visitFixed(it, cycle, leaders, ok) {
				return true
			}
		}
		return false
	case *core.Choice:
		all := len(n.Alts) > 0
		for _, alt := range n.Alts {
			all = k.visitFixed(alt.Body, cycle, leaders, ok) && all
		}
		return all
	case *core.Repeat:
		if n.Max == 0 {
			return false
		}
		read := k.visitFixed(n.Body, cycle, leaders, ok)
		return read && n.Min > 0
	case *core.Opt:
		k.visitFixed(n.Body, cycle, leaders, ok)
		return false
	case *core.Look:
		k.visitFixed(n.Body, cycle, leaders, ok)
		return false
	case *core.Capture:
		return k.visitFixed(n.Body, cycle, leaders, ok)
	case *core.Drop:
		return k.visitFixed(n.Body, cycle, leaders, ok)
	case *core.Text:
		return k.visitFixed(n.Body, cycle, leaders, ok)
	case *core.Label:
		return k.visitFixed(n.Body, cycle, leaders, ok)
	case *core.Missing:
		return k.visitFixed(n.Body, cycle, leaders, ok)
	case *core.Stream:
		return k.visitFixed(n.Repeat, cycle, leaders, ok)
	case *core.Recover:
		// The skip runs where the body failed, so what the body reads is not certain to be read.
		k.visitFixed(n.Body, cycle, leaders, ok)
		k.visitFixed(n.Skip, cycle, false, ok)
		return false
	case *core.Lit, *core.ClassNode, *core.Any, *core.Pred, *core.BindNode, *core.Cut,
		*core.Succeed, *core.FailNode, *core.Anchor:
		return false
	}
	if k.containsSource(n) {
		*ok = false
	}
	return false
}

// restBounded reports whether the paths contain no scanning source, up to the end of the parse
// through every call of each rule whose body they end, so that they examine a bounded amount of
// input.
func (k *classifier) restBounded(paths []*cont) bool {
	budget := leadBudget
	ended := map[endKey]bool{}
	var visit func(p *cont) bool
	visit = func(p *cont) bool {
		for ; p != nil; p = p.next {
			k.control.Poll()
			if budget--; budget < 0 {
				return false
			}
			for _, n := range p.items {
				if n == nil {
					continue
				}
				if a, ok := n.(*core.Anchor); ok && a.Kind == core.EndInput {
					return true
				}
				if isRightOperand(n) || k.containsSource(n) {
					return false
				}
			}
			if p.next != nil {
				continue
			}
			switch p.end {
			case endOps:
				return false
			case endRule:
				key := endKey{p.end, p.rule}
				if ended[key] {
					return true
				}
				ended[key] = true
				for _, s := range k.sites {
					if s.callee == p.rule && !visit(s.cont) {
						return false
					}
				}
			}
			return true
		}
		return true
	}
	for _, p := range paths {
		if !visit(p) {
			return false
		}
	}
	return true
}

// readsEarlier reports whether a later run of the alternative of u can take other steps than the
// first after the calls and literals that the comparison removed from it as shared with a path
// that ends where the alternative runs again (contSpec.ended). passed holds what the alternative
// passes up to the last of them (leads).
//
// Where the removed calls consume input, the alternative runs again at the position after them,
// where they match nothing. After them it evaluates the same expressions at the same position in
// both runs, so it takes the same steps unless something that it reads differs. What can differ
// is what depends on the input or the position before that point:
//
//   - The value of a capture that begins there, whether or not the capture is made: a capture
//     before the alternative or around it, one that holds a removed call, one between removed
//     calls, and one of each rule that the alternative looks into before the last removed call.
//     Captures do not leave their rule, so a predicate or a binding of the alternative or of such
//     a rule must read one for the steps to differ. An action cannot make a rule fail.
//   - Whether ^ or ^^ matches there.
//
// A variable has the same value in both runs unless a binding in the alternative gave it one that
// read such a capture: a binding on the way from one run to the other stands before a left call of
// the cycle, and the grammar is not accepted when the cycle reads the variable.
func (k *classifier) readsEarlier(u *unit, passed map[core.Node]bool) bool {
	alt := u.choice.Alts[u.index].Body
	if names, _ := k.capturesBefore(u); k.readsCaptureOf(alt, passed, names) {
		return true
	}
	for n := range passed {
		switch n := n.(type) {
		case *core.Anchor:
			if n.Kind == core.BeginInput || n.Kind == core.BeginLine {
				return true
			}
		case *core.Call:
			if body := k.ruleBody(k.rules[n.Rule].Name); body != nil && k.readsCaptureOf(body, passed, nil) {
				return true
			}
		}
	}
	return false
}

// endedReadsOn makes committing refuse a path that reentryPaths ended (contSpec.ended) when the
// comparison removed from it a call or literal that can consume input and the alternative reads
// something before the end of it (readsEarlier). It is on by default; the variable is a test hook.
var endedReadsOn = true

// readsCaptureOf reports whether a predicate or a binding in n reads a capture that is named in
// names or that passed holds.
func (k *classifier) readsCaptureOf(n core.Node, passed map[core.Node]bool, names map[string]bool) bool {
	early := maps.Clone(names)
	if early == nil {
		early = map[string]bool{}
	}
	core.Walk(n, func(n core.Node) {
		if c, ok := n.(*core.Capture); ok && passed[n] {
			early[c.Name] = true
		}
	})
	if len(early) == 0 {
		return false
	}
	reads := false
	read := func(t core.ActionExpr) {
		if s, ok := t.(*core.SlotRef); ok && early[s.Name] {
			reads = true
		}
	}
	core.Walk(n, func(n core.Node) {
		k.control.Poll()
		switch n := n.(type) {
		case *core.Pred:
			core.WalkActionExpr(n.Action, read)
		case *core.BindNode:
			core.WalkActionExpr(n.Action, read)
		}
	})
	return reads
}

// readsStart reports whether the alternative of u can take other steps in a call of its rule at the
// position where it runs than in the call that evaluates it now: what comes before the
// alternative in its rule can consume input, so the two calls can start at different positions,
// and a predicate or a binding of the alternative reads a capture that begins before it. In
// x = c:"#"? (("c" &{$c != nil})? v ")" / r "+"), with r = "n" / x "*", v = "c" w / "b" x and a
// scanning w, the call of x after "#" evaluates v after the c, and the call at the c, which the
// growth of r makes, evaluates v at the c.
func (k *classifier) readsStart(u *unit) bool {
	names, consumes := k.capturesBefore(u)
	return consumes && k.readsCaptureOf(u.choice.Alts[u.index].Body, nil, names)
}

// startReadsOn makes withoutReentry keep the paths that enter the growth again when the
// alternative reads something before it that depends on where its rule started (readsStart). It
// is on by default; the variable is a test hook.
var startReadsOn = true

// capturesBefore returns the names of the captures of the rule of the alternative unit u that
// begin before the alternative on a path to it, and whether what comes before it can consume
// input.
func (k *classifier) capturesBefore(u *unit) (names map[string]bool, consumes bool) {
	alt := u.choice.Alts[u.index].Body
	names = map[string]bool{}
	nothing := func(n core.Node) bool {
		for {
			c, ok := n.(*core.Capture)
			if !ok {
				return k.consumesNothing(n)
			}
			n = c.Body
		}
	}
	add := func(n core.Node) {
		consumes = consumes || !nothing(n)
		core.Walk(n, func(n core.Node) {
			if c, ok := n.(*core.Capture); ok {
				names[c.Name] = true
			}
		})
	}
	var find func(n core.Node) bool
	find = func(n core.Node) bool {
		if n == alt {
			return true
		}
		if s, ok := n.(*core.Seq); ok {
			i := slices.IndexFunc(s.Items, find)
			if i < 0 {
				return false
			}
			for _, before := range s.Items[:i] {
				add(before)
			}
			return true
		}
		if !slices.ContainsFunc(core.Children(n), find) {
			return false
		}
		switch n := n.(type) {
		case *core.Capture:
			names[n.Name] = true
		case *core.Repeat:
			// An earlier iteration can come before the alternative.
			consumes = true
		}
		return true
	}
	if body := k.ruleBody(u.rule); !find(body) {
		// The alternative stands in a line of an Operators Rule.
		add(body)
		consumes = true
	}
	return names, consumes
}
