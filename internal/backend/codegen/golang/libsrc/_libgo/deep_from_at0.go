//go:build sxir_deep_at0

package libgo

// deepFrom is 0 in the test build sxir_deep_at0: every call of a rule with a resumable form runs it on
// the frame stack (deep_from.go).
const deepFrom = 0
