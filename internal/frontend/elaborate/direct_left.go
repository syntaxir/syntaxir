package elaborate

import "syntaxir.dev/sxir/internal/ir/core"

// DirectLeftCalls makes a step rule (core.Policy.Step) of each rule Bi of the shape of Mechanism C of
// design record 083 (Fewer Evaluations at Equal Units): a rule called only from the body of a
// left-recursion leader L, whose body begins with the left call of L. A parse that is not a Document,
// not observed and inserts no tokens calls Bi from L's body without the generic call protocol, and
// answers the left call from the growth of L in progress at the position, through the operation that
// answers any call by a growing result. Every event of the plain call is kept. Off, both go through
// the call protocol.
const DirectLeftCalls = "direct-left-calls"

// DecideSteps sets core.Policy.Step on the rules of m that have the shape of Mechanism C and whose
// site decide allows (DirectLeftCalls), and returns how many it set. The attributes of m must be
// current (core.Analyze): the shape reads the nullability of the nodes. The shape is:
//
//   - L is a leader, reads no variables and is not nullable, and its body is a choice;
//   - each alternative of L's body is either a call of a rule Bi at level 0, possibly captured, or an
//     expression none of whose left calls reaches L by left calls;
//   - each Bi is not memoized in an ordinary parse, is no leader, reads no variables, is called from
//     that alternative only, and its body is a sequence whose first item is the left call of L at
//     level 0, possibly captured, and whose rest makes no left call that reaches L;
//   - neither L nor any Bi contains a #recover, a #missing literal, a predicate, a binding or a
//     #stream repetition.
//
// The left calls of the rest of Bi and of the other alternatives do not reach L, so no call there
// reads the growing result of L at the position through the left call: L is not nullable, so the
// rest of Bi starts after the position in every step whose left call succeeded.
func DecideSteps(m *core.Module, decide Decide) int {
	calls := make([]int, len(m.Rules))
	for _, r := range m.Rules {
		if r == nil {
			continue
		}
		core.Walk(r.Body, func(n core.Node) {
			switch c := n.(type) {
			case *core.Call:
				if c.Rule < len(calls) {
					calls[c.Rule]++
				}
			case *core.Nest:
				if c.Rule < len(calls) {
					calls[c.Rule]++
				}
			}
		})
	}
	reach := leftReach(m)
	set := 0
	for _, l := range m.Rules {
		if l == nil || !l.Policy.Leader || len(l.Policy.Vars) > 0 || l.Body.Attrs().Nullable || !plainBody(l.Body) {
			continue
		}
		ch, ok := l.Body.(*core.Choice)
		if !ok {
			continue
		}
		var steps []*core.Rule
		for _, a := range ch.Alts {
			if b := stepOf(m, l, a.Body, calls, reach); b != nil {
				steps = append(steps, b)
				continue
			}
			if reachesLeft(m, a.Body, l.ID, reach) {
				steps = nil
				break
			}
		}
		for _, b := range steps {
			if decide == nil || decide(DirectLeftCalls, RuleSite{b.ID, b.Name}) {
				b.Policy.Step = true
				uncaptured(b.Body.(*core.Seq).Items[0]).(*core.Call).Left = true
				set++
			}
		}
	}
	return set
}

// stepOf returns the rule Bi that the alternative n of the body of the leader l calls, if Bi is a step
// rule of l (DecideSteps), or nil.
func stepOf(m *core.Module, l *core.Rule, n core.Node, calls []int, reach [][]bool) *core.Rule {
	c, ok := uncaptured(n).(*core.Call)
	if !ok || c.Level != 0 || c.Rule == l.ID || c.Rule >= len(m.Rules) {
		return nil
	}
	b := m.Rules[c.Rule]
	if b == nil || b.Policy.Leader || b.Policy.Memo && !b.Policy.Transient || len(b.Policy.Vars) > 0 || calls[b.ID] != 1 || !plainBody(b.Body) {
		return nil
	}
	seq, ok := b.Body.(*core.Seq)
	if !ok || len(seq.Items) == 0 {
		return nil
	}
	if left, ok := uncaptured(seq.Items[0]).(*core.Call); !ok || left.Rule != l.ID || left.Level != 0 {
		return nil
	}
	for _, it := range seq.Items[1:] {
		if reachesLeft(m, it, l.ID, reach) {
			return nil
		}
		if !it.Attrs().Nullable {
			break
		}
	}
	return b
}

// uncaptured returns n without the captures around it.
func uncaptured(n core.Node) core.Node {
	for {
		c, ok := n.(*core.Capture)
		if !ok || c.Project != "" {
			return n
		}
		n = c.Body
	}
}

// plainBody reports that n contains no #recover, #missing literal, predicate, binding or #stream
// repetition: the forms whose events depend on more than the position and the input.
func plainBody(n core.Node) bool {
	ok := true
	core.Walk(n, func(x core.Node) {
		switch x.(type) {
		case *core.Recover, *core.Missing, *core.Pred, *core.BindNode, *core.Stream:
			ok = false
		}
	})
	return ok
}

// leftCalls appends to acc the rules that n may call before it consumes input. It reports false for
// an expression whose left calls it does not know (an Operators Rule), which the callers treat as
// reaching every rule.
func leftCalls(n core.Node, acc []int) ([]int, bool) {
	switch x := n.(type) {
	case nil:
		return acc, true
	case *core.Call:
		return append(acc, x.Rule), true
	case *core.OperatorsRule:
		return acc, false
	case *core.Seq:
		for _, it := range x.Items {
			var ok bool
			if acc, ok = leftCalls(it, acc); !ok {
				return acc, false
			}
			if !it.Attrs().Nullable {
				break
			}
		}
		return acc, true
	}
	for _, c := range core.Children(n) {
		var ok bool
		if acc, ok = leftCalls(c, acc); !ok {
			return acc, false
		}
	}
	return acc, true
}

// leftReach returns, for each rule, the rules that its body reaches by left calls, itself excluded
// unless it is on a cycle of them; a rule whose left calls are unknown reaches every rule.
func leftReach(m *core.Module) [][]bool {
	n := len(m.Rules)
	direct := make([][]int, n)
	unknown := make([]bool, n)
	for i, r := range m.Rules {
		if r == nil {
			continue
		}
		var ok bool
		direct[i], ok = leftCalls(r.Body, nil)
		unknown[i] = !ok
	}
	reach := make([][]bool, n)
	for i := range m.Rules {
		seen := make([]bool, n)
		stack := []int{i}
		for len(stack) > 0 {
			k := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if unknown[k] {
				for j := range seen {
					seen[j] = true
				}
				break
			}
			for _, j := range direct[k] {
				if j < n && !seen[j] {
					seen[j] = true
					stack = append(stack, j)
				}
			}
		}
		reach[i] = seen
	}
	return reach
}

// reachesLeft reports that a left call of n is a call of the rule l or reaches it by left calls.
func reachesLeft(m *core.Module, n core.Node, l int, reach [][]bool) bool {
	calls, ok := leftCalls(n, nil)
	if !ok {
		return true
	}
	for _, k := range calls {
		if k == l || k >= len(reach) || reach[k][l] {
			return true
		}
	}
	return false
}
