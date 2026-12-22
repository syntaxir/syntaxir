package corepass

import (
	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/core"
)

// Threshold rules.
//
// A threshold rule is a rule that calls no rule whose evaluations a parse outside a Document keeps as
// threshold entries when they go far (see "Evaluations of Rules" in spec/runtime/parsing.md, the
// threshold policy): its body has a repetition without an upper bound or a #recover, or is an
// Operators Rule, and the rule is not record-covered. A record-covered rule needs no entry, because
// the records of its sites answer its walks again from a start: it reads no variable, has no action,
// predicate or binding, no #recover, Operators Rule or #stream, and each of its repetitions without
// an upper bound is a scan site, or a run site free of the environment with a minimum of 0 whose
// element has no repetition without an upper bound. The test reads the rules as written and the site
// numbers only, no result of the classifier, so every backend finds the same rules.

// ThresholdRules returns, by rule ID, whether each rule of m, which has no value-free twins, is a
// threshold rule; sites numbers the sites of m, rules[i] is what the numbering read of rule i, and
// action[i] reports that rule i has an action. A non-nil control polls for cancellation.
func ThresholdRules(m *core.Module, sites *Sites, rules []SiteRule, action []bool, control *cancel.Control) []bool {
	out := make([]bool, len(m.Rules))
	for _, r := range m.Rules {
		control.Poll()
		if r == nil {
			continue
		}
		var vars []string
		if r.ID < len(rules) {
			vars = rules[r.ID].Vars
		}
		out[r.ID] = thresholdRule(r, sites, len(vars) > 0 || r.ID < len(action) && action[r.ID])
	}
	return out
}

// thresholdRule reports whether r is a threshold rule; uncovered reports that it reads a variable or
// has an action.
func thresholdRule(r *core.Rule, sites *Sites, uncovered bool) bool {
	// far reports a construct whose evaluation can go far: an unbounded repetition, a #recover or an
	// Operators Rule. covered reports that the rule is record-covered so far.
	far, calls := false, false
	covered := !uncovered
	core.Walk(r.Body, func(n core.Node) {
		switch n := n.(type) {
		case *core.Call, *core.Nest:
			calls = true
		case *core.Recover, *core.OperatorsRule:
			far, covered = true, false
		case *core.Stream, *core.Pred, *core.BindNode:
			covered = false
		case *core.Repeat:
			if n.Max >= 0 {
				return
			}
			far = true
			covered = covered && (sites.Scan[n] != 0 || recordedRun(n, sites))
		}
	})
	return !calls && far && !covered
}

// recordedRun reports whether the repetition rep is a run site free of the environment, with a
// minimum of 0, whose element has no repetition without an upper bound: a walk again from a start
// takes the record of the start before its first iteration.
func recordedRun(rep *core.Repeat, sites *Sites) bool {
	site := sites.Run[rep]
	if site == 0 || rep.Min != 0 || !sites.EnvFree(site) {
		return false
	}
	bounded := true
	core.Walk(rep.Body, func(x core.Node) {
		if r, ok := x.(*core.Repeat); ok && r.Max < 0 {
			bounded = false
		}
	})
	return bounded
}
