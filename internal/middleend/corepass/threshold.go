package corepass

import (
	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/core"
)

// Threshold rules.
//
// A threshold rule is a rule that calls no rule whose evaluations a parse outside a Document keeps as
// threshold entries when they go far (see "Threshold Entries" in spec/runtime/parsing.md): its body has
// a repetition without an upper bound or a #recover, or is an Operators Rule, and the rule is not
// covered by records. A rule covered by records needs no entry, because the records of its sites answer
// its walks again from a start: it has no action, binding, #recover, Operators Rule or #stream, its
// predicates read captures only as operands of len (cheapCaptures), and each of its repetitions without an
// upper bound, at any depth, is a scan site, or a run site that has a minimum of 0 or builds no list
// (listFree). Its predicates may read variables: such a rule binds none, so an evaluation keeps the values
// that it starts with, and the records of a run site whose element reads them are kept by those values
// (Sites.RunKeys).
//
// This is the only place that decides it. The test reads the rules as written and the site numbers only,
// no result of the classifier, so every backend finds the same rules; the compiler carries the answer as
// core.Policy.Threshold.

// NoCaptureBetween, when set, leaves the captures out of the test of listFree, for the negative control
// of its tests; nothing else sets it.
var NoCaptureBetween bool

// ThresholdMutation, when not zero, admits a construct that the definition of a rule covered by records
// excludes, for the negative controls of its tests; nothing else sets it.
var ThresholdMutation int

// The constructs that ThresholdMutation admits.
const (
	ThresholdAdmitBindings = 1 + iota // a binding of a variable
	ThresholdAdmitCaptures            // any read of a capture by a predicate
)

// ThresholdRules returns, by rule ID, whether each rule of m, which has no value-free twins, is a
// threshold rule; sites numbers the sites of m, and action[i] reports that rule i has an action. A non-nil
// control polls for cancellation.
func ThresholdRules(m *core.Module, sites *Sites, action []bool, control *cancel.Control) []bool {
	out := make([]bool, len(m.Rules))
	for _, r := range m.Rules {
		control.Poll()
		if r != nil {
			out[r.ID] = thresholdRule(r, sites, r.ID < len(action) && action[r.ID])
		}
	}
	return out
}

// thresholdRule reports whether r, which has an action if action is set, is a threshold rule.
func thresholdRule(r *core.Rule, sites *Sites, action bool) bool {
	// far reports a construct whose evaluation can go far: an unbounded repetition, a #recover or an
	// Operators Rule. covered reports that the rule is covered by records so far.
	far, calls := false, false
	covered := !action
	free := map[*core.Repeat]bool{}
	listFree(r.Body, false, free)
	core.Walk(r.Body, func(n core.Node) {
		switch n := n.(type) {
		case *core.Call, *core.Nest:
			calls = true
		case *core.Recover, *core.OperatorsRule:
			far, covered = true, false
		case *core.Stream:
			covered = false
		case *core.BindNode:
			covered = covered && ThresholdMutation == ThresholdAdmitBindings
		case *core.Pred:
			covered = covered && (cheapCaptures(n.Action) || ThresholdMutation == ThresholdAdmitCaptures)
		case *core.Repeat:
			if n.Max >= 0 {
				return
			}
			far = true
			covered = covered && (sites.Scan[n] != 0 || sites.Run[n] != 0 && (n.Min == 0 || free[n]))
		}
	})
	return !calls && far && !covered
}

// cheapCaptures reports whether t, the expression of a predicate in a rule that calls no rule, reads
// captures only as the operands of len. Such a capture is a node, a list of nodes or nil, never a string
// value, so its length costs a constant however far it reaches. Any other read can cost the length of the
// capture at every evaluation, which no record saves: its text in a stream, or what an expression builds
// from it.
func cheapCaptures(t core.ActionExpr) bool {
	if _, ok := t.(*core.SlotRef); ok {
		return false
	}
	if b, ok := t.(*core.Builtin); ok && b.Func == "len" && len(b.Args) == 1 {
		if _, ok := b.Args[0].(*core.SlotRef); ok {
			return true
		}
	}
	for _, x := range core.ActionExprChildren(t) {
		if !cheapCaptures(x) {
			return false
		}
	}
	return true
}

// listFree adds to free the repetitions in n that build no list in any backend: those in an
// #atomic, a discard, a negative lookahead or a positive lookahead without a capture outside its nested
// repetitions (core.Look.Captures), with no capture between; drop reports that n is in one. A walk of a run
// site with a minimum above 0 takes the record of its walk only after its first iterations: one that builds
// a list then copies the rest of the recorded list behind them, a cost of the length of the walk each time,
// and one that builds none costs a constant.
//
// The expression of a positive lookahead with such a capture builds the values that its place asks for,
// those beside the capture included.
func listFree(n core.Node, drop bool, free map[*core.Repeat]bool) {
	switch n := n.(type) {
	case nil:
		return
	case *core.Text, *core.Drop:
		drop = true
	case *core.Look:
		drop = drop || n.Neg || !n.Captures
	case *core.Capture:
		drop = drop && NoCaptureBetween
	case *core.Repeat:
		if drop {
			free[n] = true
		}
	}
	for _, x := range core.Children(n) {
		listFree(x, drop, free)
	}
}
