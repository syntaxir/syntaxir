//go:build !sxir_s4_arm1

package vm

// s4Arm2 reports that the engine keeps the position and the units in locals of its loop (arm 2 of
// the prototype); arm 1 runs the operations over the parser's state.
const s4Arm2 = true
