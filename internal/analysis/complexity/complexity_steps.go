package complexity

import (
	"fmt"

	"syntaxir.dev/sxir/internal/ir/core"
)

// --- Steps of a growth ---
//
// A step of a growth after the first evaluates the body of the leader again at the position where
// it grows, with its left calls reading the seed. A step that fails is dropped: the growth ends
// with the seed, and the parser goes on at the end of the seed with what follows the calls that
// started the growth. What the step examined after the seed can then be examined again, though
// no unit failed: the failure can lie after a scanning source in a part of the body that no unit
// holds, as in S = (S "a" / "b") T with T = "c" / "d" [a-z]* "!", where the source and the "!"
// that fails after it are in the last alternative of T, after the group that holds the growing
// unit S "a".
//
// The step is checked as a unit that starts at the end of the seed. Its paths are the step tails
// of the leader: what the body evaluates after a left call of a leader that reads the seed, made
// in the body or through left calls of other rules of the cycle, up to the end of the body. Its
// continuations are what follows the calls that start the growth, as for a growing unit. It is
// checked when a tail contains a scanning source and can fail after it.
//
// The unit is a unit of the set of calls that nest at one end too: collectRestarts reads its
// shared calls with each continuation. Its continuations follow the calls that start the growth,
// so they have always left the body of the leader, and the rule that a shared call adds is the
// one in whose body the continuation is at the shared call (recordShared).

// addStepUnits adds the unit of a step after the first of the growth of each leader whose step
// tails contain a scanning source and can fail after it. It runs before the units are checked
// and before the call sites that nest at one end are computed, which read the shared calls of
// the units.
func (k *classifier) addStepUnits() {
	for _, r := range k.rules {
		if !k.reach[r.Name] || !k.an.Leaders[r.Name] {
			continue
		}
		cycle := k.an.Cycle[r.Name]
		tails, nullCall, ok := k.memberStartsOf(r.Name, &cont{end: endRule, rule: r.Name}, cycle)
		if ok && nullCall != nil && nullLeaderCallOn {
			// The step tail after the call is not compared: where the leader matches nothing, the
			// call of the cycle after it runs at the position where the growth started, and the
			// growth that it starts there can be one of another leader.
			caller := r.Name
			for _, st := range k.sites {
				if core.Node(st.call) == nullCall {
					caller = st.caller
					break
				}
			}
			k.reason(r.Name, k.posOf(k.ruleBody(r.Name)), "a step of the growth of %s can call a rule of its cycle after the left call %s at %s, of a leader that can match nothing, before it consumes input, in a cycle with more than one leader, which the classifier does not analyze",
				r.Name, k.showOf(nullCall), at(caller, k.posOf(nullCall)))
		}
		u := &unit{id: len(k.units), kind: unitStep, rule: r.Name, expr: k.ruleBody(r.Name), pos: k.posOf(k.ruleBody(r.Name)),
			self: tails, calls: map[string]bool{}, cycle: cycle}
		if !ok {
			// Without the tails nothing bounds what a dropped step examines; report it when a
			// rule of the cycle contains a scanning source.
			if src := k.cycleSource(cycle); src != nil {
				u.src, u.hasSource = src, true
				u.unsupported = "its body reaches left calls of its cycle through expressions that the classifier does not follow"
				k.units = append(k.units, u)
			}
			continue
		}
		var src *source
		for _, t := range tails {
			if s := k.tailFailsAfterSource(t); s != nil {
				src = s
				break
			}
		}
		if src == nil {
			continue
		}
		u.src, u.hasSource = src, true
		if u.conts, ok = k.growthStarts(cycle); !ok {
			u.unsupported = "its cycle grows from calls whose bodies the classifier does not follow"
		}
		for _, t := range tails {
			for c := t; c != nil; c = c.next {
				for _, it := range c.items {
					if it != nil {
						walkNodes(it, func(x core.Node) {
							k.control.Poll()
							if rule, ok := k.calledRule(x); ok {
								u.calls[rule] = true
							}
						})
					}
				}
			}
		}
		k.units = append(k.units, u)
	}
}

// nullLeaderCallOn makes addStepUnits refuse a step of the growth of a leader that can call a
// rule of its cycle after a left call of a leader that can match nothing, before it consumes
// input, in a cycle with more than one leader (memberStartsOf). It is on by default; the variable
// is a test hook.
var nullLeaderCallOn = true

// tailFailsAfterSource returns a scanning source of the step tail t after which the tail can fail,
// up to the end of the body of the leader, or nil. As for a unit, the tail can fail after a
// source when one of its items can, or when an item that can fail follows one that contains a
// source.
func (k *classifier) tailFailsAfterSource(t *cont) *source {
	var items []core.Node
	for c := t; c != nil; c = c.next {
		for _, it := range c.items {
			if it != nil {
				items = append(items, it)
			}
		}
	}
	for i, it := range items {
		if k.failsAfterSource(it) {
			return k.sourceIn(it)
		}
		if !k.containsSource(it) {
			continue
		}
		for _, later := range items[i+1:] {
			if !k.succeedsOf(later) {
				return k.sourceIn(it)
			}
		}
	}
	return nil
}

// sourceIn returns the first scanning source in n: one that the walk recorded at a node in n, or
// the source of a rule that n calls.
func (k *classifier) sourceIn(n core.Node) *source {
	var found *source
	walkNodes(n, func(x core.Node) {
		if found != nil {
			return
		}
		if rule, ok := k.markedRule(x); ok {
			found = k.actionSource[rule]
			return
		}
		if k.srcNodes[x] {
			found = k.walkedAt(x)
			if found != nil {
				return
			}
		}
		if rule, ok := k.calledRule(x); ok && k.ruleSrc[rule] != nil {
			found = k.ruleSrc[rule]
		}
	})
	if found == nil {
		found = &source{pos: k.posOf(n), what: k.showOf(n)}
	}
	return found
}

// walkedAt returns the source that the walk recorded at the node n, or nil.
func (k *classifier) walkedAt(n core.Node) *source {
	pos := k.posOf(n)
	for _, r := range k.rules {
		for _, s := range k.walked[r.Name] {
			if s.pos == pos && (s.scan == nil || s.scan == n) {
				return s
			}
		}
	}
	return nil
}

// cycleSource returns a scanning source that a rule of the cycle contains, or nil.
func (k *classifier) cycleSource(cycle int) *source {
	for _, r := range k.rules {
		if k.reach[r.Name] && k.an.Cyclic[r.Name] && k.an.Cycle[r.Name] == cycle && k.ruleSrc[r.Name] != nil {
			return k.ruleSrc[r.Name]
		}
	}
	return nil
}

// checkStepUnit checks the unit of a step of a growth after the first. It starts at the end of
// the seed, where the parser goes on with what follows the calls that started the growth when the
// step fails.
//
// Each tail is compared with the continuations on its own, as each growing alternative is: a
// tail that examined input beyond its first character matched it, and a call that it shares with
// a continuation is answered at the end of the seed for both.
func (k *classifier) checkStepUnit(u *unit) {
	for _, self := range k.selfPaths(u) {
		if ok, what := k.committing(u, self, u.conts); !ok {
			if decidedUnitsOn {
				tail := *u
				tail.self = self
				if decided, _ := k.unitDecided(&tail, u.conts); decided {
					continue
				}
			}
			u.nc, u.witness = true, what
			return
		}
	}
}

// selfPaths returns the sets of paths of the unit that are compared with its continuations: each
// step tail on its own for the unit of a step, and the paths of the unit together for the others.
func (k *classifier) selfPaths(u *unit) [][]*cont {
	if u.kind != unitStep {
		return [][]*cont{u.self}
	}
	out := make([][]*cont, len(u.self))
	for i, t := range u.self {
		out[i] = []*cont{t}
	}
	return out
}

// stepMessage describes a step that is not committing.
func (k *classifier) stepMessage(u *unit) string {
	return fmt.Sprintf("%s of %s at %s can fail after %s and is not committing against %s",
		u.kind, u.rule, at(u.rule, u.pos), u.src, u.witness)
}
