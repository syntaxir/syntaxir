//go:build sxir_long

package engine_test

import "testing"

// TestProcessActionTestsPassWithoutMutant runs the tests of TestProcessActionTestsKillArithmeticMutants on the code
// as it is: if they failed here, their failure would show nothing about a mutant.
func TestProcessActionTestsPassWithoutMutant(t *testing.T) {
	t.Parallel()
	processActionTests().Check(t)
}
