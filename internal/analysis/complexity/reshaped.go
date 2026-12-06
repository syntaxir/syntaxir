package complexity

import (
	"slices"

	"syntaxir.dev/sxir/internal/ir/core"
)

// reshapedIndexOn makes an element taken by an index from a value that the view can reshape take
// the shape of the whole value. It is on by default; the variable is a test hook, whose off setting
// is the classifier that gave such an element the shape of an element of the value of the view,
// which a rewrite that turns a tuple into one of its members makes smaller than the member that the
// grammar as written takes.
var reshapedIndexOn = true

// computeReshaped finds the rules, the captures and the capture names of the rules that the start
// rule reaches whose values the view can reshape (Rewrites That Change Values in
// spec/proofs/cost-view.md): a rule whose body the view rewrites, or that calls such a rule, and a capture whose
// expressions are not those of the grammar as written, or that calls such a rule. The view
// rewrites more than the rewrites that change a value, so this can only overstate.
func (k *classifier) computeReshaped() {
	src := k.facts.source.Module
	k.reshapedRules = map[string]bool{}
	k.reshapedCaps = map[string]map[string]bool{}
	k.reshapedFields = map[string]bool{}
	callsIn := func(n core.Node) []string {
		var out []string
		walkNodes(n, func(y core.Node) {
			if name, ok := k.calledRule(y); ok {
				out = append(out, name)
			}
		})
		return out
	}
	calls := map[string][]string{}
	for _, r := range k.rules {
		if !k.reach[r.Name] {
			continue
		}
		if r.Body != src.Rules[k.ruleIDs[r.Name]].Body {
			k.reshapedRules[r.Name] = true
		}
		calls[r.Name] = callsIn(r.Body)
	}
	reshapedCall := func(c string) bool { return k.reshapedRules[c] }
	for changed := true; changed; {
		changed = false
		for r, cs := range calls {
			if !k.reshapedRules[r] && slices.ContainsFunc(cs, reshapedCall) {
				k.reshapedRules[r], changed = true, true
			}
		}
	}
	for rule, caps := range k.captures {
		written := map[string][]core.Node{}
		walkNodes(src.Rules[k.ruleIDs[rule]].Body, func(n core.Node) {
			if cp, ok := n.(*core.Capture); ok {
				written[cp.Name] = append(written[cp.Name], cp.Body)
			}
		})
		for name, bodies := range caps {
			re := len(bodies) != len(written[name])
			for _, b := range bodies {
				re = re || !slices.Contains(written[name], b) || slices.ContainsFunc(callsIn(b), reshapedCall)
			}
			if re {
				if k.reshapedCaps[rule] == nil {
					k.reshapedCaps[rule] = map[string]bool{}
				}
				k.reshapedCaps[rule][name] = true
				k.reshapedFields[name] = true
			}
		}
	}
}

// reshapedValue reports whether the value of t, in the action expressions of the rule of tc, can
// include a value that the view reshapes: whether t reads a capture or a member that
// computeReshaped finds, an operand value of an Operators Rule whose body it finds, or a lambda
// parameter whose list or fold can. A parameter of a fold whose steps growthOf follows, which tc
// does not hold, counts whenever the view reshapes a value. Variables hold no such value, since no
// predicate and no binding reads one.
func (k *classifier) reshapedValue(t core.ActionExpr, tc actionCtx) bool {
	if len(k.reshapedRules) == 0 && len(k.reshapedFields) == 0 {
		return false
	}
	inner := map[*core.Lambda]bool{}
	found := false
	core.WalkActionExpr(t, func(x core.ActionExpr) {
		switch x := x.(type) {
		case *core.Lambda:
			inner[x] = true
		case *core.Member:
			found = found || x.Field != "" && k.reshapedFields[x.Field]
		case *core.Local:
			switch {
			case x.Kind != core.LocalParam:
				found = found || k.reshapedRules[tc.rule]
			case inner[x.Lambda]:
				// A parameter of a lambda inside t, over a list that t reads.
			default:
				p, ok := tc.params[x.Name]
				found = found || !ok || p.reshaped
			}
		case *core.SlotRef:
			found = found || k.reshapedCaps[tc.rule][x.Name]
		}
	})
	return found
}
