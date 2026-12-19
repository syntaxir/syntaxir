package core

// The shapes of direct left recursion that the build decides on (Policy.Step, Policy.Loop): the left
// calls of a node, the rules that the body of each rule reaches by left calls, and the alternatives of a
// leader that a growth loop evaluates (LoopAlts).

// Uncaptured returns n without the captures around it, other than a projected one.
func Uncaptured(n Node) Node {
	for {
		c, ok := n.(*Capture)
		if !ok || c.Project != "" {
			return n
		}
		n = c.Body
	}
}

// PlainBody reports that n contains no #recover, #missing literal, predicate, binding or #stream
// repetition: the forms whose events depend on more than the position and the input.
func PlainBody(n Node) bool {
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

// LeftReach returns, for each rule, the rules that its body reaches by left calls, itself excluded
// unless it is on a cycle of them; a rule whose left calls are unknown reaches every rule. The
// attributes of m must be current (Analyze): left calls read the nullability of the nodes.
func LeftReach(m *Module) [][]bool {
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

// ReachesLeft reports that a left call of n is a call of the rule l or reaches it by left calls, where
// reach is LeftReach of the module of n.
func ReachesLeft(n Node, l int, reach [][]bool) bool {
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

// CallCounts returns the number of the Call and Nest nodes of the rules of m that call each rule.
func CallCounts(m *Module) []int {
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
	return calls
}

// LoopAlt is an alternative of the body of a leader with a growth loop (LoopAlts).
type LoopAlt struct {
	// Step is the step rule that the alternative calls, at level 0 and possibly captured, or nil.
	Step *Rule
	// Left is the left call of the leader that begins the step: the first item of the body of Step,
	// or, for an alternative of the inline form, of the alternative's sequence; nil for a base
	// alternative, which makes no left call that reaches the leader.
	Left *Call
}

// LoopAlts returns the alternatives of the body of the rule l in order, if l has the shape of a growth
// loop (design record 103, Eligible Leaders), and false otherwise. calls is CallCounts of m and reach
// is LeftReach of m. The shape is:
//
//   - l is a leader, reads no variables, is not nullable, and its body is a choice;
//   - each alternative is a step alternative or a base alternative. A step alternative is a call of a
//     step rule Bi at level 0, possibly captured, or a sequence whose first item is the left call of l
//     at level 0, possibly captured (the inline form). A step rule is no leader, is not memoized in an
//     ordinary parse, reads no variables, is called from that alternative only, and its body is such
//     a sequence. The rest of the sequence makes no left call that reaches l. A base alternative makes no
//     left call that reaches l;
//   - at least one alternative is a step alternative;
//   - neither l nor any Bi contains a #recover, a #missing literal, a predicate, a binding or a #stream
//     repetition.
//
// The attributes of m must be current (Analyze).
func LoopAlts(m *Module, l *Rule, calls []int, reach [][]bool) ([]LoopAlt, bool) {
	if l == nil || !l.Policy.Leader || len(l.Policy.Vars) > 0 || l.Body.Attrs().Nullable || !PlainBody(l.Body) {
		return nil, false
	}
	ch, ok := l.Body.(*Choice)
	if !ok {
		return nil, false
	}
	alts := make([]LoopAlt, len(ch.Alts))
	steps := 0
	for i, a := range ch.Alts {
		if left, ok := leftStep(m, l, a.Body, reach); ok {
			alts[i] = LoopAlt{Left: left}
			steps++
			continue
		}
		if b := stepRule(m, l, a.Body, calls, reach); b != nil {
			alts[i] = LoopAlt{Step: b, Left: Uncaptured(b.Body.(*Seq).Items[0]).(*Call)}
			steps++
			continue
		}
		if ReachesLeft(a.Body, l.ID, reach) {
			return nil, false
		}
	}
	if steps == 0 {
		return nil, false
	}
	return alts, true
}

// leftStep returns the left call of the leader l that begins n, if n is a sequence whose first item is
// the left call of l at level 0, possibly captured, and whose rest makes no left call that reaches l.
func leftStep(m *Module, l *Rule, n Node, reach [][]bool) (*Call, bool) {
	seq, ok := n.(*Seq)
	if !ok || len(seq.Items) == 0 {
		return nil, false
	}
	left, ok := Uncaptured(seq.Items[0]).(*Call)
	if !ok || left.Rule != l.ID || left.Level != 0 {
		return nil, false
	}
	for _, it := range seq.Items[1:] {
		if ReachesLeft(it, l.ID, reach) {
			return nil, false
		}
		if !it.Attrs().Nullable {
			break
		}
	}
	return left, true
}

// StepRule returns the rule Bi that the alternative n of the body of the leader l calls, if Bi is a
// step rule of l: a call of Bi at level 0, possibly captured, where Bi is no leader, is not memoized
// in an ordinary parse, reads no variables, is called from n only, has no #recover, #missing literal,
// predicate, binding or #stream repetition, and its body begins with the left call of l
// (leftStep). It returns nil otherwise. calls is CallCounts of m and reach is LeftReach of m.
func StepRule(m *Module, l *Rule, n Node, calls []int, reach [][]bool) *Rule {
	return stepRule(m, l, n, calls, reach)
}

func stepRule(m *Module, l *Rule, n Node, calls []int, reach [][]bool) *Rule {
	c, ok := Uncaptured(n).(*Call)
	if !ok || c.Level != 0 || c.Rule == l.ID || c.Rule >= len(m.Rules) {
		return nil
	}
	b := m.Rules[c.Rule]
	if b == nil || b.Policy.Leader || b.Policy.Memo && !b.Policy.Transient || len(b.Policy.Vars) > 0 || calls[b.ID] != 1 || !PlainBody(b.Body) {
		return nil
	}
	if _, ok := leftStep(m, l, b.Body, reach); !ok {
		return nil
	}
	return b
}
