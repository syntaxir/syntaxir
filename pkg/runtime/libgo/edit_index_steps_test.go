//go:build !sxir_long

package libgo

// editIndexCapEdits is the number of edits of the first seed of TestEditIndexMatchesPoints in the default
// tier; the long tier (sxir_long) runs the whole log, 65,536 edits, the cap at which the depth bound is
// stated, from edit_index_steps_long_test.go.
const editIndexCapEdits = 8192
