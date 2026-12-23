//go:build !sxir_reference_library_literals

package libgo

// literalsInPlace lets the library's literal matches compare a literal without a value in place in a
// parse that reads its whole input in place and does not track it, as the parser compares the short
// literals it prints, and compare its first byte before the rest. The reference build
// (sxir_reference_library_literals) takes the general path of the match for every literal and compares
// through strings.HasPrefix.
const literalsInPlace = true
