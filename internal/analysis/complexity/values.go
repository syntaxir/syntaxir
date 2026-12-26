package complexity

import (
	"slices"

	"syntaxir.dev/sxir/internal/ir/core"
)

// values are the value conditions of the rules of a module: where a predicate can read a value.
// The rules of the view that change values, which keep only ≡E,X, are off there, because
// spec/proofs/grammar-laws.md states ≡E for an expression only in a context that reads no value
// of it in a predicate. Elsewhere the rules apply.
type values struct {
	// reads holds, for each rule, the names of its captures that a predicate or a binding of the
	// rule reads.
	reads []map[string]bool
	// valued holds the rules whose value reaches such a capture: the rules called, through
	// positions that keep their value, from inside such a capture, and so on from their bodies.
	valued []bool
	// actionReads holds, for each rule, the names of captures that an action of the rule reads:
	// its own action, the actions of the lines of its Operators Rule and those of the rules
	// inlined into it (core.Nest). A rewrite that makes such a name resolve to another capture
	// is off (rebinds), since the value that the action reads would not be a reshaped value
	// (spec/proofs/cost-view.md, Rewrites That Change Values).
	actionReads []map[string]bool
}

// valueReaders computes the value conditions of the rules of m.
func valueReaders(m *core.Module) *values {
	v := &values{reads: make([]map[string]bool, len(m.Rules)), valued: make([]bool, len(m.Rules)),
		actionReads: make([]map[string]bool, len(m.Rules))}
	var work []int
	mark := func(n core.Node) {
		for _, id := range valueCalls(n) {
			if !v.valued[id] {
				v.valued[id] = true
				work = append(work, id)
			}
		}
	}
	for i, r := range m.Rules {
		v.actionReads[i] = actionReads(m, r)
		reads := map[string]bool{}
		core.Walk(r.Body, func(n core.Node) {
			var t core.ActionExpr
			switch n := n.(type) {
			case *core.Pred:
				t = n.Action
			case *core.BindNode:
				t = n.Action
			default:
				return
			}
			core.WalkActionExpr(t, func(t core.ActionExpr) {
				if s, ok := t.(*core.SlotRef); ok {
					reads[s.Name] = true
				}
			})
		})
		if len(reads) == 0 {
			continue
		}
		v.reads[i] = reads
		core.Walk(r.Body, func(n core.Node) {
			if c, ok := n.(*core.Capture); ok && reads[c.Name] {
				mark(c.Body)
			}
		})
	}
	for len(work) > 0 {
		id := work[len(work)-1]
		work = work[:len(work)-1]
		mark(m.Rules[id].Body)
	}
	return v
}

// actionReads returns the names of the captures that the actions of r read: its own action, the
// actions of the lines of its Operators Rule and the actions of the rules inlined into its body.
// The names of the scopes of lines and inlined rules are merged with those of the rule, which can
// only turn off more rewrites.
func actionReads(m *core.Module, r *core.Rule) map[string]bool {
	names := map[string]bool{}
	read := func(t core.ActionExpr) {
		if t == nil {
			return
		}
		core.WalkActionExpr(t, func(t core.ActionExpr) {
			if s, ok := t.(*core.SlotRef); ok {
				names[s.Name] = true
			}
		})
	}
	if r.Finish.Kind == core.FinishAction {
		read(r.Finish.Action)
	}
	core.Walk(r.Body, func(n core.Node) {
		if n, ok := n.(*core.Nest); ok {
			if f := m.Rules[n.Rule].Finish; f.Kind == core.FinishAction {
				read(f.Action)
			}
		}
	})
	if o, ok := r.Body.(*core.OperatorsRule); ok {
		for _, l := range o.Lines() {
			read(l.Action)
		}
	}
	return names
}

// rebinds reports whether n, moved by a rewrite into or out of a repetition, has a capture of the
// scope it stands in whose name an action of the rule cur reads: (R4) and (R5) of
// spec/proofs/grammar-laws.md turn X? X* into X* and X X* into X+, and a capture of X that belonged
// to the scope around it then belongs to an iteration, so the action reads another capture under
// that name. The captures inside a repetition or an inlined rule of n belong to scopes of their own,
// which the rewrite keeps. A predicate or a binding that reads the name turns the rewrite off
// through observed.
func (v *values) rebinds(cur int, n core.Node) bool {
	reads := v.actionReads[cur]
	if !rebindChecksOn || len(reads) == 0 {
		return false
	}
	var walk func(n core.Node) bool
	walk = func(n core.Node) bool {
		switch n := n.(type) {
		case *core.Repeat, *core.Nest, *core.Stream:
			return false
		case *core.Capture:
			if reads[n.Name] {
				return true
			}
		}
		return slices.ContainsFunc(core.Children(n), walk)
	}
	return walk(n)
}

// rebindChecksOn turns on rebinds. It is off only in the tests, as the mutant that rewrites a
// capture that an action reads into another scope.
var rebindChecksOn = true

// observed reports whether a predicate of the rule cur can read a value in ns: one contains a
// capture whose name a predicate of the rule reads, or calls, in positions that keep their value, a
// rule whose value reaches such a capture. The rules that change values do not rewrite such a
// node, whose captures they would move or merge.
func (v *values) observed(cur int, ns ...core.Node) bool {
	reads := v.reads[cur]
	for _, n := range ns {
		found := false
		core.Walk(n, func(x core.Node) {
			if c, ok := x.(*core.Capture); ok && reads[c.Name] {
				found = true
			}
		})
		if found {
			return true
		}
		for _, id := range valueCalls(n) {
			if v.valued[id] {
				return true
			}
		}
	}
	return false
}

// valueCalls returns the rules that n calls in positions that can keep their value: all but those
// under a discard, a negative lookahead, and a positive lookahead outside its captures. A capture
// in a positive lookahead keeps its value beside the tuple of its scope, where actions and
// predicates read it. A negative lookahead has no captures and a capture under a discard is an
// error, so no value survives them.
func valueCalls(n core.Node) []int {
	dropped := map[*core.Call]bool{}
	drop := func(n core.Node) {
		core.Walk(n, func(x core.Node) {
			if c, ok := x.(*core.Call); ok {
				dropped[c] = true
			}
		})
	}
	core.Walk(n, func(x core.Node) {
		switch x := x.(type) {
		case *core.Drop:
			drop(x.Body)
		case *core.Look:
			if x.Neg {
				drop(x.Body)
				return
			}
			kept := map[*core.Call]bool{}
			core.Walk(x.Body, func(y core.Node) {
				if c, ok := y.(*core.Capture); ok {
					core.Walk(c.Body, func(z core.Node) {
						if r, ok := z.(*core.Call); ok {
							kept[r] = true
						}
					})
				}
			})
			core.Walk(x.Body, func(y core.Node) {
				if c, ok := y.(*core.Call); ok && !kept[c] {
					dropped[c] = true
				}
			})
		}
	})
	var out []int
	core.Walk(n, func(x core.Node) {
		if c, ok := x.(*core.Call); ok && !dropped[c] {
			out = append(out, c.Rule)
		}
	})
	return out
}
