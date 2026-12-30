package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// moveMutant is a goMutant of a function of the head (its receiver).
type moveMutant struct{ name, file, head, fn, old, new string }

// moveMutants change in one way each how a Document of the Go library brings the positions of reused
// values up to date (document.go): by one shift per reused value, which the memo entry keeps. The
// shift of a resumed run element is a run mutant (document_runs_mutants_test.go).
var moveMutants = []moveMutant{
	{"a hit places no shift", "document.go", "func (p *Parser) ", "documentMove", "e.node = p.placeStep(e.node, x.shift)\n", ""},
	{"an entry does not keep the shift it returned", "document.go", "func (p *Parser) ", "documentMove", "x.shift = 0\n", ""},
	{"a hit shifts a value that no edit moved", "document.go", "func (p *Parser) ", "documentMove", "if x := e.x; x != nil && x.shift != 0 {\n\t\tif e.node != nil {\n\t\t\te.node = p.placeStep(e.node, x.shift)", "if x := e.ext(nil); true {\n\t\tif e.node != nil {\n\t\t\te.node = p.placeStep(e.node, x.shift+1)"},
	{"a value-less entry takes a step", "document.go", "func (p *Parser) ", "documentMove", "if e.node != nil {\n\t\t\te.node = p.placeStep(e.node, x.shift)", "if true {\n\t\t\te.node = p.placeStep(e.node, x.shift)"},
	{"a shift takes no step", "document.go", "func (p *Parser) ", "placeStep", "p.poll()\n", ""},
	{"a shift takes two steps", "document.go", "func (p *Parser) ", "placeStep", "p.poll()\n", "p.poll()\n\tp.poll()\n"},
}

// moveTests returns the tests that TestMutantsOfDocumentMoves runs with each mutant. They take half a minute without one,
// so that run is in the long tier; the default tier runs them in this package.
func moveTests(t *testing.T) *mutanttest.Tests {
	t.Helper()
	tests := libTests(t, "TestDocumentMove.*", "TestDocumentShiftIsOneStep", "TestDocumentLimit.*EqualsFresh", "TestDocumentEarlierTreesKeepTheirPositions", "TestDocumentStepResultsHaveCurrentPositions", "TestPrivateDocument.*")
	tests.CheckedBy = "TestMovesPassWithoutMutant"
	return tests
}

// TestMutantsOfDocumentMoves is the proof that the shift and step tests of document_test.go,
// document_move_chunked_test.go and document_step_positions_test.go hold how the Go library brings
// reused values up to date: with the source of each mutant, one of them fails.
func TestMutantsOfDocumentMoves(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	tests := moveTests(t)
	for _, m := range moveMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedLib(t, m.file, m.head, m.fn, m.old, m.new)
			out, err := tests.Mutated(t, overlay).CombinedOutput()
			if err == nil {
				t.Fatalf("the shift tests pass with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: Test") {
				t.Fatalf("the mutant %q fails no shift test:\n%s", m.name, out)
			}
		})
	}
}
