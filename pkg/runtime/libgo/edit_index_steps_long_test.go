//go:build sxir_long

package libgo

// editIndexCapEdits is the number of edits of the first seed of TestEditIndexMatchesPoints in the long
// tier: the whole log; see edit_index_steps_test.go for the default tier.
const editIndexCapEdits = 1 << 16
