package core

// KeepsCallState reports whether an evaluation of the rule body n, whether it matches or fails, leaves
// the state that a rule call saves for its caller as it found it: the cut flag, which it does not read
// either, the capture trail, the capture-frame stack and the variables. The calls in n restore that
// state themselves, so only the nodes of n decide. A node that writes the state, or that the runtime
// evaluates in a scope that it enters itself, does not keep it, even where an enclosing node restores
// it: the function of a body with a cut begins with the flag of its caller.
//
// The position, the recovered errors and the insertions of missing tokens are not of this state: a
// call that fails restores them in any case.
func KeepsCallState(n Node) bool {
	keeps := true
	Walk(n, func(n Node) {
		switch n := n.(type) {
		case *Lit, *ClassNode, *Any, *Anchor, *Seq, *Choice, *Opt, *Look, *Succeed, *FailNode, *Call, *Text, *Drop,
			*Pred, *Label, *Scan, *ClassRun, *Terminal:
		case *Repeat:
			// An element with a scope of its own takes a frame from the stack.
			keeps = keeps && n.Scope == nil
		default:
			// Cut, Capture and BindNode write the state; Nest, OperatorsRule, Recover, Missing and Stream
			// enter scopes of the runtime.
			keeps = false
		}
	})
	return keeps
}
