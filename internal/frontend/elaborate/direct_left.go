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
	calls := core.CallCounts(m)
	reach := core.LeftReach(m)
	set := 0
	for _, l := range m.Rules {
		if l == nil || !l.Policy.Leader || len(l.Policy.Vars) > 0 || l.Body.Attrs().Nullable || !core.PlainBody(l.Body) {
			continue
		}
		ch, ok := l.Body.(*core.Choice)
		if !ok {
			continue
		}
		var steps []*core.Rule
		for _, a := range ch.Alts {
			if b := core.StepRule(m, l, a.Body, calls, reach); b != nil {
				steps = append(steps, b)
				continue
			}
			if core.ReachesLeft(a.Body, l.ID, reach) {
				steps = nil
				break
			}
		}
		for _, b := range steps {
			if decide == nil || decide(DirectLeftCalls, RuleSite{b.ID, b.Name}) {
				b.Policy.Step = true
				core.Uncaptured(b.Body.(*core.Seq).Items[0]).(*core.Call).Left = true
				set++
			}
		}
	}
	return set
}

// GrowthLoops makes a growth loop of each left-recursion leader L of the shape of design record 103
// (core.LoopAlts): L's body is a choice of step alternatives, each a call of a step rule of the shape of
// DecideSteps or a sequence that begins with the left call of L, and of base alternatives whose left
// calls do not reach L. A parse that is not a Document, not observed and inserts no tokens evaluates
// the growth of L at a position as one loop over L's body with the step rules inlined and the left
// calls answered by the loop's current result, making every event of the growth in the same order.
// Off, every leader grows through the call protocol. It acts on its own: with direct-left-calls off
// the loop still applies, and with the loop off direct-left-calls still applies.
const GrowthLoops = "growth-loops"

// DecideLoops sets core.Policy.Loop on the leaders of m that have the shape of a growth loop
// (core.LoopAlts) and whose site decide allows (GrowthLoops), and returns how many it set. The
// attributes of m must be current (core.Analyze).
func DecideLoops(m *core.Module, decide Decide) int {
	var calls []int
	var reach [][]bool
	set := 0
	for _, l := range m.Rules {
		if l == nil || !l.Policy.Leader {
			continue
		}
		if reach == nil {
			calls, reach = core.CallCounts(m), core.LeftReach(m)
		}
		if _, ok := core.LoopAlts(m, l, calls, reach); !ok {
			continue
		}
		if decide == nil || decide(GrowthLoops, RuleSite{l.ID, l.Name}) {
			l.Policy.Loop = true
			set++
		}
	}
	return set
}
