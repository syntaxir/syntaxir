//go:build !sxir_reference_expect_advance

package state

// ExpectAdvance lets a failure at or past the farthest position of a parse that does not record expectations
// move the position of the record that holds the placeholder, instead of resetting the record and
// adding the placeholder again. The reference build (sxir_reference_expect_advance) takes the full
// record path for every such failure.
const ExpectAdvance = true
