//go:build sxir_reference_plain_call_state

package print

// callStateByBody is false in the reference build: the printed call of every plain rule saves and
// restores the state of its caller.
const callStateByBody = false
