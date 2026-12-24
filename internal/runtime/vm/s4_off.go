//go:build !sxir_s4

package vm

// s4Enabled reports that the bytecode backend runs the S4 engine for each module its loader accepts.
const s4Enabled = false

// S4Mutant is "" outside the builds of the engine (s4_on.go).
const S4Mutant = ""
