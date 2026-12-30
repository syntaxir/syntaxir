package bytecode

// MaxMarkChanges is the bound on the changes of one state in the check of the marks.
const MaxMarkChanges = maxMarkChanges

// MarkWork is the work of the check of the marks of a body: the instructions visited, the registers in
// the states that they passed on, the most changes of one state, and the states that the check gave up on.
type MarkWork struct{ Visits, Nodes, Changes, Widened int }

// CheckMarks checks the marks of the body f of a rule whose value has the shape value, or is nil.
func CheckMarks(f *Flow, value *FlowShapeOf) (MarkWork, error) {
	c := newMarkCheck(f, markEnd{shape: value, own: value != nil})
	err := c.run()
	w := MarkWork{Visits: c.visits, Nodes: c.nodes, Widened: c.widened}
	for _, n := range c.changes {
		w.Changes = max(w.Changes, n)
	}
	return w, err
}
