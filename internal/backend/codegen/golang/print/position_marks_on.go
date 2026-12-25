//go:build !sxir_reference_position_marks

package print

// positionOnlyMarks reports that a mark whose state changes nothing but the position is printed as a
// position-only mark (PosMark) and reset by its position (the reference build turns it off).
const positionOnlyMarks = true
