//go:build !sxir_reference_position_marks

package print_test

// positionMarksReference is false in the default build, which prints the position-only marks of the choices
// that change nothing but the position.
const positionMarksReference = false
