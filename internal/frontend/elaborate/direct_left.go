package elaborate

import (
	"slices"

	"syntaxir.dev/sxir/internal/ir/core"
)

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
	shapes := m.GrowthShapes(false)
	leaders := make([]int, 0, len(shapes))
	for id := range shapes {
		leaders = append(leaders, id)
	}
	slices.Sort(leaders)
	set := 0
	for _, id := range leaders {
		for i, s := range shapes[id].Steps {
			b := m.Rules[s]
			if decide == nil || decide(DirectLeftCalls, RuleSite{b.ID, b.Name}) {
				b.Policy.Step = true
				shapes[id].Left[i].Left = true
				set++
			}
		}
	}
	return set
}
