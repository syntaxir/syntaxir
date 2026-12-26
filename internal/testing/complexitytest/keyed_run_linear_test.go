package complexitytest

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
)

// TestKeyedRunUnitsLinear checks that the compute units of a fresh parse of the keyed run grow
// linearly on every engine backend.
func TestKeyedRunUnitsLinear(t *testing.T) {
	p, err := Compile(KeyedRunSource())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range Backends {
		s, err := Measure(p, KeyedRunInput, KeyedRunSizes, b, Cap)
		if err != nil {
			t.Fatalf("%s: %v", BackendName(b), err)
		}
		if got := Classify(s); got != Linear {
			t.Errorf("%s: %v (slopes %.2f) classified %v, want %v", BackendName(b), s.Costs, s.Slopes(), got, Linear)
		}
	}
}

// TestKeyedRunDocumentUnitsLinear checks that the first parse of a new Document of the keyed run grows
// linearly in its compute units on every engine backend.
func TestKeyedRunDocumentUnitsLinear(t *testing.T) {
	p, err := Compile(KeyedRunSource())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range Backends {
		s, err := MeasureDocument(p, KeyedRunInput, KeyedRunSizes, b, Cap)
		if err != nil {
			t.Fatalf("%s: %v", BackendName(b), err)
		}
		if got := Classify(s); got != Linear {
			t.Errorf("%s: document %v (slopes %.2f) classified %v, want %v", BackendName(b), s.Costs, s.Slopes(), got, Linear)
		}
	}
}

// TestKeyedRunSuffixCopyMutantFails checks that the mutant of the suffix copy, which copies the suffix
// of the record of each walk and charges a unit for each element, is not linear on the keyed run.
func TestKeyedRunSuffixCopyMutantFails(t *testing.T) {
	p, err := Compile(KeyedRunSource())
	if err != nil {
		t.Fatal(err)
	}
	mutant := p.WithTuning(state.Tuning{SkipMut: state.SkipCopySuffix})
	for _, b := range Backends {
		s, err := Measure(mutant, KeyedRunInput, KeyedRunSizes, b, Cap)
		if err != nil {
			t.Fatalf("%s: %v", BackendName(b), err)
		}
		if got := Classify(s); got == Linear {
			t.Errorf("%s: mutant classified %v (slopes %.2f), want non-linear", BackendName(b), got, s.Slopes())
		}
	}
}
