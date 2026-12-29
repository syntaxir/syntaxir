package elaborate

import "syntaxir.dev/sxir/internal/ir/core"

// markMerged sets core.Policy.Merged on the value-free twins of the merged rules of m, whose calls a
// Document parse makes as calls of the rule, without the value (spec/runtime/parsing.md, Evaluations of
// Rules). mixed reports, by the ID of a rule, whether its body has a repetition that meets the conditions
// of a run site and whose iterations have values in the rule.
//
// A rule can be merged if a parse can reach both the rule and its twin from the start rules. It is merged
// if it is mixed, or if the body of a merged rule calls it or its twin, wherever the call stands. The call
// graph and the twins of m decide this, and no setting of the compiler does. The call graph must be
// computed (core.CallGraph).
func markMerged(m *core.Module, mixed []bool) {
	reached := make([]bool, len(m.Rules))
	work := []int{}
	reach := func(id int) {
		if !reached[id] {
			reached[id] = true
			work = append(work, id)
		}
	}
	for _, s := range m.Starts {
		reach(s)
	}
	for len(work) > 0 {
		m.Control.Poll()
		id := work[len(work)-1]
		work = work[:len(work)-1]
		for _, to := range m.Calls[id] {
			reach(to)
		}
	}
	// rule holds the rule of each form, a rule or a twin.
	rule := make([]*core.Rule, len(m.Rules))
	for _, r := range m.Rules {
		if rule[r.ID] == nil {
			rule[r.ID] = r
		}
		if r.Twin != nil {
			rule[r.Twin.ID] = r
		}
	}
	merge := func(r *core.Rule) {
		if r.Twin != nil && reached[r.ID] && reached[r.Twin.ID] && !r.Twin.Policy.Merged {
			r.Twin.Policy.Merged = true
			work = append(work, r.ID)
		}
	}
	for _, r := range m.Rules {
		if mixed[r.ID] {
			merge(r)
		}
	}
	for len(work) > 0 {
		m.Control.Poll()
		id := work[len(work)-1]
		work = work[:len(work)-1]
		for _, to := range m.Calls[id] {
			merge(rule[to])
		}
	}
}
