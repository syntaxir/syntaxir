//go:build !sxir_reference_action_direct

package state

// ActionDirect lets a rule whose action returns one of its captures (=> $x) finish with the value of
// that capture without evaluating the action program (Rule.SetAction). The reference build
// (sxir_reference_action_direct) evaluates every action program.
const ActionDirect = true
