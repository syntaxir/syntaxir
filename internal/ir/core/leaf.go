package core

// Leaf rules (design record 095, Leaf Reuse).

// LeafRules reports, by rule ID, the leaf rules of m: a rule that no ordinary parse memoizes, that is
// no left-recursion leader, is on no cycle of the call graph (Policy.Rec), reads no variable, has no
// #recover, #missing or #stream, no unbounded repetition (a scan included) and no Operators Rule in
// its body, and calls only leaf rules. An unbounded repetition covers the scan, run and skip-run sites,
// and the threshold rules (design record 097), which store a memo entry after a long evaluation that
// a reuse would leave out. A rule that calls only leaf rules is on no cycle, so
// the leaf rules are those that remain when every rule that fails a condition, or calls one that
// does, is removed.
func LeafRules(m *Module) []bool {
	leaf := make([]bool, len(m.Rules))
	for _, r := range m.Rules {
		m.Control.Poll()
		if r != nil {
			leaf[r.ID] = ownLeaf(r)
		}
	}
	for changed := true; changed; {
		changed = false
		for _, r := range m.Rules {
			m.Control.Poll()
			if r == nil || !leaf[r.ID] {
				continue
			}
			Walk(r.Body, func(n Node) {
				var callee int
				switch n := n.(type) {
				case *Call:
					callee = n.Rule
				case *Nest:
					callee = n.Rule
				default:
					return
				}
				if leaf[r.ID] && (callee < 0 || callee >= len(leaf) || !leaf[callee]) {
					leaf[r.ID] = false
					changed = true
				}
			})
		}
	}
	return leaf
}

// ownLeaf reports whether the rule r meets the conditions of a leaf rule that do not depend on the
// rules it calls.
func ownLeaf(r *Rule) bool {
	p := r.Policy
	if p.Memo && !p.Transient || p.Leader || p.Rec || len(p.Vars) > 0 {
		return false
	}
	ok := true
	Walk(r.Body, func(n Node) {
		switch n := n.(type) {
		case *Recover, *Missing, *Stream, *OperatorsRule:
			ok = false
		case *Repeat:
			if n.Max < 0 || n.Site != 0 || n.ScanSite != 0 || n.Run != 0 {
				ok = false
			}
		case *Scan:
			if n.Max < 0 || n.Site != 0 {
				ok = false
			}
		}
	})
	return ok
}
