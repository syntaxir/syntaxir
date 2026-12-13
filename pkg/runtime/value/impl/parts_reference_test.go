//go:build sxir_reference_flat_document_runs

package valueimpl

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// checkShape has nothing to check in the reference form: a run is its array of elements.
func checkShape(t *testing.T, p ptree, want []pelem) {
	t.Helper()
	if p.Len() != len(want) {
		t.Fatalf("Len %d, want %d", p.Len(), len(want))
	}
}

// TestPartsWindow checks that the window of the reference form is the whole array, as it is and not a copy.
func TestPartsWindow(t *testing.T) {
	want := randElems(rand.New(rand.NewPCG(7, 8)), 0, 0, 700)
	p := NewParts[pelem, int](want)
	win, base, owned := p.Window(300)
	if base != 0 || owned || len(win) != len(want) {
		t.Fatalf("Window(300) is %d elements from %d, owned %v", len(win), base, owned)
	}
	moved := slices.Clone(want)
	for i := range moved {
		moved[i] = moved[i].Shifted(5)
	}
	checkParts(t, p.Shift(5), moved)
}
