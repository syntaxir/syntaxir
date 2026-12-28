package complexity

import "syntaxir.dev/sxir/internal/ir/core"

// --- Growth that carries a growing result ---

// checkCarriedGrowth checks condition 5. A leader R of a left-recursion cycle called where another
// leader S of the cycle grows begins a growth of its own there, from a result that includes the
// growing result of S when a left call of R's body reaches S. That growth is a scanning source in
// the step of S's growth that calls R: no two steps share it, since each reads another growing
// result of S. It repeats input that later steps cover when both of these hold.
//
//   - The step can drop R's result and still grow: the call is in a lookahead, an option, a
//     repetition or the base of a #recover, or in an alternative followed by an alternative that
//     begins with a left call, or in the body of a rule of the cycle that is not a leader (the
//     classifier does not follow what the callers of such a rule do after it fails).
//   - The growth of R can go on past the end of the growing result of S over input with which the
//     growth of the cycle goes on too: what follows the left calls of S in R's body, followed by
//     what follows R, and what follows the seed reads of the cycle's leaders outside R's body,
//     can begin with the same character.
//
// When the first characters differ, R grows past the result of S only where the growth of the
// cycle stops, so at most once for each growth.
func (k *classifier) checkCarriedGrowth() {
	seen := map[string]bool{}
	for _, s := range k.sites {
		r := s.callee
		if !k.reach[s.caller] || !k.an.Leaders[r] || !k.an.Cyclic[s.caller] || !k.sameCycle(s.caller, r) ||
			!s.mayStart || s.caller == r || seen[s.caller+"\x00"+r] {
			continue
		}
		if !k.dropsResult(s) {
			continue
		}
		cycle := k.an.Cycle[r]
		followed := true
		for _, lead := range k.rules {
			sname := lead.Name
			if sname == r || !k.an.Leaders[sname] || k.an.Cycle[sname] != cycle {
				continue
			}
			carry, ok := k.carryPaths(r, sname, s.caller, cycle)
			if !ok && followed {
				followed = false
				seen[s.caller+"\x00"+r] = true
				k.reason(s.caller, k.posOf(s.call), "the call %s at %s can grow %s where %s grows, and the classifier cannot follow the left calls of %s",
					r, at(s.caller, k.posOf(s.call)), r, sname, r)
			}
			if len(carry) == 0 {
				continue
			}
			if !k.firstPaths(carry, k.followFor(cycle, false)).intersects(k.growthGoesOn(cycle, r)) {
				continue
			}
			seen[s.caller+"\x00"+r] = true
			k.cause(CauseRegrowth, ClassPoly, 2, s.caller, k.posOf(s.call),
				"%s: the call %s at %s grows %s where %s grows, from the growing result of %s, so each step of the growth of %s grows %s again over the same input",
				degreeText(ClassPoly, 2), r, at(s.caller, k.posOf(s.call)), r, sname, sname, sname, r)
			break
		}
	}
}

// dropsResult reports whether the step that makes the call s can drop the result of the call and
// still grow (checkCarriedGrowth).
func (k *classifier) dropsResult(s *site) bool {
	if !k.an.Leaders[s.caller] {
		return true
	}
	for _, u := range s.units {
		switch u.kind {
		case unitLookahead, unitOption, unitIteration, unitRecover:
			return true
		case unitAlt:
			for _, later := range u.choice.Alts[u.index+1:] {
				found, through := k.leftScan(s.caller, later.Body, leftConsume, 0)
				if found || through && k.reachesCycleCall(s.caller, u.after) {
					return true
				}
			}
		}
	}
	return false
}

// carryPaths returns what follows the left calls of the leader s from which a growth of the leader
// r takes a result that includes the growing result of s: the left calls of s in the body of r,
// and in the bodies of the rules of the cycle that it reaches by left calls, other leaders
// included. A left call of r reads the growing result of r, which includes the one of s only
// through the others. So does a left call of caller, the rule whose body calls r, when it is a
// leader: its growth is in progress there, and what follows the call is a path from caller. It
// reports false, with the paths that it found, when a left call of the cycle is in an expression
// that the walk does not follow.
func (k *classifier) carryPaths(r, s, caller string, cycle int) (paths []*cont, ok bool) {
	entered := map[string]bool{r: true, caller: true}
	walk := k.leftReadsOf(&cont{items: []core.Node{k.ruleBody(r)}, end: endRule, rule: r}, nil, cycle, func(leader string) leaderCall {
		switch {
		case leader == s:
			return leaderRead
		case entered[leader]:
			return leaderPassed
		}
		entered[leader] = true
		return leaderEntered
	})
	return walk.paths, walk.ok
}

// growthGoesOn returns the first characters of what follows the seed reads of the leaders of the
// cycle outside the body of r: the input with which a later step of a growth of the cycle goes on.
// A call after something that can match nothing is a seed read where that matches nothing.
func (k *classifier) growthGoesOn(cycle int, r string) charset {
	var out charset
	for _, s := range k.sites {
		if s.caller == r || !k.an.Cyclic[s.caller] || k.an.Cycle[s.caller] != cycle || !k.an.Leaders[s.callee] ||
			k.an.Cycle[s.callee] != cycle || !s.mayStart {
			continue
		}
		out = out.union(k.firstCont(s.cont, k.followFor(cycle, true), nil))
	}
	return out
}
