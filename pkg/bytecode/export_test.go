package bytecode

// MarkWork checks the marks of the body f of a rule whose value has the shape value, or is nil, and
// returns the instructions visited and the registers in the states that they passed on.
func MarkWork(f *Flow, value *FlowShapeOf) (visits, nodes int, err error) {
	c := newMarkCheck(f, markEnd{shape: value, own: value != nil})
	err = c.run()
	return c.visits, c.nodes, err
}
