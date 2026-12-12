//go:build !sxir_reference_inline_farthest

package state

// InlineFarthest lets a parse that does not record expectations keep only the farthest failure position:
// expect, mergeExpected and the merges of memo entries and finished isolations move the position and
// keep no expectation. The reference build (sxir_reference_inline_farthest) records the expectations
// of every parse and drops them from the errors of a parse that does not record expectations.
const InlineFarthest = true
