//go:build !sxir_reference_plain_call_state

package print

// callStateByBody is true in the default build: the printed call of a plain rule saves the state of its
// caller only where the body of the rule may change it (core.KeepsCallState).
const callStateByBody = true
