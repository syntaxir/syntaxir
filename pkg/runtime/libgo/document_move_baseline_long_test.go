//go:build sxir_long

package libgo_test

import "testing"

// TestMovesPassWithoutMutant runs the tests of TestMutantsOfDocumentMoves on the code as it is: if they failed here,
// their failure would show nothing about a mutant.
func TestMovesPassWithoutMutant(t *testing.T) {
	t.Parallel()
	moveTests(t).Check(t)
}
