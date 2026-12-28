package complexity

import "syntaxir.dev/sxir/internal/ir/core"

// A fold builds nothing from the elements that it visits, but it costs their number, as a copy of
// the list does (condition 4).

// foldVisitsOn makes the visits of a fold a copying operation on the elements of its list, as
// condition 4 requires. It is on by default; the variable is a test hook, whose off setting is the
// classifier that counted only what the lambda copies, which classified
// r = "(" v:r => foldl($v, $v, (a, e) => a) / b:"b"* => $b linear, though each level of the
// recursion visits the whole list.
var foldVisitsOn = true

// foldStepFloorOn makes each step of a fold cost at least a constant whatever its accumulator
// (checkFoldGrowth). It is on by default; the variable is a test hook, whose off setting is the
// classifier that gave no cost to the steps of a fold whose accumulator is not an int and whose
// lambda copies nothing, which classified such a fold inside a lambda over another list linear.
var foldStepFloorOn = true

// convertSizeOn makes a conversion N{x} to a named node type hold what x holds. It is on by
// default; the variable is a test hook, whose off setting is the classifier that took the
// converted node for a value of constant size, which hid the size of x from the copying operations
// on N{x}.
var convertSizeOn = true

// foldVisits checks the visits of the fold call to the elements of its list, which cost their
// number whatever the lambda does. The value of the fold holds nothing of the list through them.
//
// The visits inside the lambdas around the fold, over lists that are not bounded, are the steps
// that checkFoldGrowth counts with the evaluations of those lambdas, so a list from outside them or
// built from the accumulator of one is not reported here again. What is left is what the list holds
// of the input: a call on the recursion, a capture in a positive lookahead, or any part that is
// not bounded, which makes the fold a scanning source. No list is the value of a variable, which
// is an int, a string or a Boolean.
func (k *classifier) foldVisits(call *core.Builtin, tc actionCtx) {
	if !foldVisitsOn {
		return
	}
	c := k.sizeOf(call.Args[1], tc, listSize)
	c.outer, c.vars, c.acc, c.sum = false, false, nil, 0
	k.copiedAs(call, k.actionPos(call), tc.part(false), c, "visits")
}
