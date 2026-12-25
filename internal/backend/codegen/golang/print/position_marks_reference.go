//go:build sxir_reference_position_marks

package print

// positionOnlyMarks is false in the reference build: every mark is printed as the full Mark and every
// reset as Reset, whatever the state the code between them changes.
const positionOnlyMarks = false
