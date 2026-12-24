package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// shiftReadMutants change in one way how the Go library reads the elements of a list under a shift
// (action_value.go): each read element is placed at the distance of the list.
var shiftReadMutants = []moveMutant{
	{"an element read is not shifted", "action_value.go", "func (p *Parser) ", "seqAt", "return p.shift(n, d)", "return n"},
	{"a kept element is not shifted", "action_value.go", "func (p *Parser) ", "seqElem", "x, d := items.Ref(i)\n\treturn p.shift(x, d)", "x, _ := items.Ref(i)\n\treturn x"},
}

// TestMutantsOfShiftedReads is the proof that the read tests of shift_read_test.go hold how the Go library
// reads the elements of a list under a shift: with the source of each mutant, one of them fails.
func TestMutantsOfShiftedReads(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	for _, m := range shiftReadMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedLib(t, m.file, m.head, m.fn, m.old, m.new)
			// -vet=off: the verdict reads what the tests report, and vet would only analyze the mutated code again.
			out, err := goTestLib(overlay, "-count=1", "-vet=off", "-run", "^(TestActionReadsFollowShifts|TestValItemsAtDistance)$").CombinedOutput()
			if err == nil {
				t.Fatalf("the read tests pass with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: Test") {
				t.Fatalf("the mutant %q fails no read test:\n%s", m.name, out)
			}
		})
	}
}
