//go:build !sxir_deep_at0 && !sxir_deep_at1 && !sxir_deep_off

package libgo

// deepFrom is the nesting past which calls run in their resumable form. The test builds move it, for
// the parity of the forms: sxir_deep_at0 runs every call of a rule with a resumable form in that form
// (deep_from_at0.go), sxir_deep_at1 every call past the first level (deep_from_at1.go), and
// sxir_deep_off none, as a parse without resumable forms would (deep_from_off.go).
const deepFrom = 128
