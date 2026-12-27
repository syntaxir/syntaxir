package core

import "slices"

// GrowthShape is the shape of the growth of a left-recursion leader L whose cycle L's own body
// closes: the shape of Mechanism C of design record 083, which the direct left calls of the exact
// tiers read (elaborate.DecideSteps), and with the inline form added, the eligible leaders of the
// fast tier of design record 098. The shape is:
//
//   - L is a leader, reads no variables and is not nullable, and its body is a choice;
//   - each alternative of L's body is a step alternative or a base alternative. A step alternative
//     is a call of a step rule Bi at level 0, or, in the inline form, a sequence whose first item is
//     the left call of L at level 0; either may be captured. A base alternative is an expression
//     none of whose left calls reaches L by left calls;
//   - each Bi is not memoized in an ordinary parse, is no leader, reads no variables, is called from
//     that alternative only, and its body is a sequence whose first item is the left call of L at
//     level 0, possibly captured;
//   - the suffix of each step alternative, the rest of its sequence after the left call, makes no
//     left call that reaches L;
//   - neither L nor any Bi contains a #recover, a #missing literal, a predicate, a binding or a
//     #stream repetition.
//
// So the rules of L's cycle are L and its step rules, and a call of L in L's body or in a step rule's
// body is at L's position only as the left call: L is not nullable, so a suffix starts after the
// position in every step whose left call succeeded, and a base alternative calls L only after it
// consumed input.
type GrowthShape struct {
	// Leader is the ID of L.
	Leader int
	// Steps are the IDs of the step rules Bi, in the order of the alternatives that call them.
	Steps []int
	// Inline is the number of step alternatives of the inline form.
	Inline int
	// Left are the left calls of L that read its growing result: the first items of the sequences of
	// the step alternatives, in the order of the alternatives. Every other call of L in the bodies of L
	// and its step rules is made at a later position.
	Left []*Call
}

// GrowthShapes returns the growth shapes of the leaders of m that have one, by the leader's ID;
// with inline false, a leader with a step alternative of the inline form has none. The attributes of
// m must be current (Analyze): the shape reads the nullability of the nodes.
func (m *Module) GrowthShapes(inline bool) map[int]GrowthShape {
	if !slices.ContainsFunc(m.Rules, func(r *Rule) bool { return r != nil && r.Policy.Leader }) {
		return nil
	}
	calls := make([]int, len(m.Rules))
	for _, r := range m.Rules {
		if r == nil {
			continue
		}
		Walk(r.Body, func(n Node) {
			switch c := n.(type) {
			case *Call:
				if c.Rule < len(calls) {
					calls[c.Rule]++
				}
			case *Nest:
				if c.Rule < len(calls) {
					calls[c.Rule]++
				}
			}
		})
	}
	reach := m.leftReach()
	shapes := map[int]GrowthShape{}
	for _, l := range m.Rules {
		if l == nil || !l.Policy.Leader || len(l.Policy.Vars) > 0 || l.Body.Attrs().Nullable || !plainBody(l.Body) {
			continue
		}
		ch, ok := l.Body.(*Choice)
		if !ok {
			continue
		}
		g := GrowthShape{Leader: l.ID}
		for _, a := range ch.Alts {
			if b := m.stepOf(l, a.Body, calls, reach); b != nil {
				g.Steps = append(g.Steps, b.ID)
				g.Left = append(g.Left, leftCallOf(b.Body))
				continue
			}
			if inline && m.inlineStep(l, a.Body, reach) {
				g.Inline++
				g.Left = append(g.Left, leftCallOf(Uncaptured(a.Body)))
				continue
			}
			if m.reachesLeft(a.Body, l.ID, reach) {
				ok = false
				break
			}
		}
		if ok && (len(g.Steps) > 0 || g.Inline > 0) {
			shapes[l.ID] = g
		}
	}
	return shapes
}

// stepOf returns the rule Bi that the alternative n of the body of the leader l calls, if Bi is a step
// rule of l (GrowthShape), or nil.
func (m *Module) stepOf(l *Rule, n Node, calls []int, reach [][]bool) *Rule {
	c, ok := Uncaptured(n).(*Call)
	if !ok || c.Level != 0 || c.Rule == l.ID || c.Rule >= len(m.Rules) {
		return nil
	}
	b := m.Rules[c.Rule]
	if b == nil || b.Policy.Leader || b.Policy.Memo && !b.Policy.Transient || len(b.Policy.Vars) > 0 || calls[b.ID] != 1 || !plainBody(b.Body) {
		return nil
	}
	if !m.leftFirst(l, b.Body, reach) {
		return nil
	}
	return b
}

// inlineStep reports that the alternative n of the body of the leader l is a step alternative of the
// inline form: a sequence, possibly captured, whose first item is the left call of l at level 0 and
// whose suffix makes no left call that reaches l.
func (m *Module) inlineStep(l *Rule, n Node, reach [][]bool) bool {
	return m.leftFirst(l, Uncaptured(n), reach)
}

// leftFirst reports that n is a sequence whose first item is the left call of the leader l at level
// 0, possibly captured, and whose suffix makes no left call that reaches l.
func (m *Module) leftFirst(l *Rule, n Node, reach [][]bool) bool {
	seq, ok := n.(*Seq)
	if !ok || len(seq.Items) == 0 {
		return false
	}
	if left, ok := Uncaptured(seq.Items[0]).(*Call); !ok || left.Rule != l.ID || left.Level != 0 {
		return false
	}
	for _, it := range seq.Items[1:] {
		if m.reachesLeft(it, l.ID, reach) {
			return false
		}
		if !it.Attrs().Nullable {
			break
		}
	}
	return true
}

// leftCallOf returns the left call of the sequence n, for which leftFirst holds.
func leftCallOf(n Node) *Call { return Uncaptured(n.(*Seq).Items[0]).(*Call) }

// Uncaptured returns n without the captures around it that project nothing.
func Uncaptured(n Node) Node {
	for {
		c, ok := n.(*Capture)
		if !ok || c.Project != "" {
			return n
		}
		n = c.Body
	}
}

// plainBody reports that n contains no #recover, #missing literal, predicate, binding or #stream
// repetition: the forms whose events depend on more than the position and the input.
func plainBody(n Node) bool {
	ok := true
	Walk(n, func(x Node) {
		switch x.(type) {
		case *Recover, *Missing, *Pred, *BindNode, *Stream:
			ok = false
		}
	})
	return ok
}

// leftCalls appends to acc the rules that n may call before it consumes input. It reports false for
// an expression whose left calls it does not know (an Operators Rule), which the callers treat as
// reaching every rule.
func leftCalls(n Node, acc []int) ([]int, bool) {
	switch x := n.(type) {
	case nil:
		return acc, true
	case *Call:
		return append(acc, x.Rule), true
	case *OperatorsRule:
		return acc, false
	case *Seq:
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
	for _, c := range Children(n) {
		var ok bool
		if acc, ok = leftCalls(c, acc); !ok {
			return acc, false
		}
	}
	return acc, true
}

// leftReach returns, for each rule, the rules that its body reaches by left calls, itself excluded
// unless it is on a cycle of them; a rule whose left calls are unknown reaches every rule.
func (m *Module) leftReach() [][]bool {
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
func (m *Module) reachesLeft(n Node, l int, reach [][]bool) bool {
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
