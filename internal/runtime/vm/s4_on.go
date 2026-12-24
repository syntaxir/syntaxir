//go:build sxir_s4

package vm

// s4Enabled reports that the bytecode backend runs the S4 engine for each module its loader accepts.
const s4Enabled = true

// S4Mutant names a mutant of the engine's call kinds and save sets (s4Mutate) that the programs
// loaded after it is set take, for the tests that check that the suites detect each; "" for none.
// It exists only in the builds of the engine.
var S4Mutant string
