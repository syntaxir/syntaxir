package complexitytest

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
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

// keyedRunBytesSizes are the n at which the bytes of the keyed run are measured: large enough that the lists of its
// walks outweigh the rest of the parse if each walk copies its suffix.
var keyedRunBytesSizes = []int{500, 1000, 2000}

// keyedRunBytesGrowth is the most that the bytes allocated may grow when n doubles: linear growth doubles them, and
// the growth of a slice or a table adds less than half of that. Copied suffixes make it approach 4.
const keyedRunBytesGrowth = 3

// keyedRunGrowth returns the largest growth of the bytes that a parse of the keyed run allocates on b from one size
// of keyedRunBytesSizes to the next, and the bytes.
func keyedRunGrowth(t *testing.T, p *engine.Parser, b engine.Backend) (float64, []uint64) {
	t.Helper()
	var bytes []uint64
	growth := 0.0
	for i, n := range keyedRunBytesSizes {
		bytes = append(bytes, elemReadBytes(t, p, KeyedRunInput(n), b))
		if i > 0 {
			growth = max(growth, float64(bytes[i])/float64(bytes[i-1]))
		}
	}
	return growth, bytes
}

// TestKeyedRunAllocatesLinearly checks the work of the keyed run apart from its units, which a copy that counts none
// leaves linear: the bytes that a fresh parse allocates grow linearly on every engine backend. The mutant of the
// suffix copy must fail the check. It is not parallel: it measures the bytes that the process allocates.
func TestKeyedRunAllocatesLinearly(t *testing.T) {
	p, err := Compile(KeyedRunSource())
	if err != nil {
		t.Fatal(err)
	}
	mutant := p.WithTuning(state.Tuning{SkipMut: state.SkipCopySuffix})
	for _, b := range Backends {
		if growth, bytes := keyedRunGrowth(t, p, b); growth > keyedRunBytesGrowth {
			t.Errorf("%s: %v bytes at %v grow by %.2f when n doubles, not linear", BackendName(b), bytes, keyedRunBytesSizes, growth)
		}
		if growth, bytes := keyedRunGrowth(t, mutant, b); growth <= keyedRunBytesGrowth {
			t.Errorf("%s: the suffix copy passes the check: %v bytes at %v grow by %.2f", BackendName(b), bytes, keyedRunBytesSizes, growth)
		}
	}
}
