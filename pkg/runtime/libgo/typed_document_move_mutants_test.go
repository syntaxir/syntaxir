package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// typedMoveMutants lose the sharing of the values that the moves of a typed Document parse copy
// (typed_document_move.go) in one way each, with the receiver of the function they change.
var typedMoveMutants = []struct {
	goMutant
	head string
}{
	{goMutant{"a string node is copied wherever it is reached", "typed_document_move.go", "match", "if c, ok := m.matches[x]; ok {\n\t\treturn c\n\t}\n", ""}, "func (m *TMove) "},
	{goMutant{"a published string node is copied wherever it is reached", "typed_document_move.go", "pubOf", "if c, ok := m.pubs[n]; ok {\n\t\treturn c\n\t}\n", ""}, "func (m *TMove) "},
	{goMutant{"each move forgets the copies of the moves before it", "typed_document_move.go", "tmove", "\tm.finish()\n\treturn out\n", "\tm.finish()\n\tclear(m.matches)\n\tclear(m.pubs)\n\tclear(m.seqs)\n\tif p.mover != nil {\n\t\tp.mover.TMoveForget()\n\t}\n\treturn out\n"}, "func (p *TParser) "},
	{goMutant{"every shift takes the copies of the first", "typed_document_move.go", "turn", "if m.Shift != 0 && m.Shift != shift {", "if false {"}, "func (m *TMove) "},
	{goMutant{"a shift forgets the copies of the one before it", "typed_document_move.go", "turn", "m.others[m.Shift] = m.tmoveCopies\n", ""}, "func (m *TMove) "},
}

// TestTypedMoveMutants is the proof that TestTypedMoveSharing holds the sharing of the moved values:
// with the source of each mutant, it fails.
func TestTypedMoveMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	for _, m := range typedMoveMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedLib(t, m.file, m.head, m.fn, m.old, m.new)
			// -vet=off: the verdict reads what the test reports, and vet would only analyze the mutated code again.
			out, err := goTestLib(overlay, "-count=1", "-vet=off", "-run", "^TestTypedMoveSharing$").CombinedOutput()
			if err == nil {
				t.Fatalf("the sharing test passes with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestTypedMoveSharing") {
				t.Fatalf("the mutant %q fails no sharing test:\n%s", m.name, out)
			}
		})
	}
}
