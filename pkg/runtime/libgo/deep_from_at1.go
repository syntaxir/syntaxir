//go:build sxir_deep_at1 && !sxir_deep_at0

package libgo

// deepFrom is 1 in the test build sxir_deep_at1: the calls past the first level of nesting run their
// resumable form, so that plain and resumable frames meet (deep_from.go).
const deepFrom = 1
