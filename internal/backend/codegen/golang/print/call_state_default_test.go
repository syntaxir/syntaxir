//go:build !sxir_reference_plain_call_state

package print_test

// callStateReference is false in the default build, which saves the state of the caller of a plain rule
// only where the body may change it.
const callStateReference = false
