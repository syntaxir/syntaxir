package bench

import (
	"testing"
)

// generatedParseAllocs are the allocations of one run of the generated untyped Parse on the input of
// BenchmarkParse (input 1), in code-point and in byte positions, measured at the head of the fix of the
// regression that made the escaping shifter of the list operations allocate per call (record 082). The
// bound of a run is the count plus max(16, 1%) of it, the tolerance of the board.
var generatedParseAllocs = map[string]struct{ codepoints, bytes float64 }{
	"JSON": {codepoints: 473, bytes: 472},
	"CSV":  {codepoints: 258, bytes: 257},
	"XML":  {codepoints: 558, bytes: 556},
}

// TestGeneratedParseAllocations bounds the allocations of the generated untyped Parse of JSON, CSV and XML,
// in both position units, so that a change which makes a parse allocate per element again fails.
func TestGeneratedParseAllocations(t *testing.T) {
	for i := range workloads {
		w := &workloads[i]
		want, ok := generatedParseAllocs[w.name]
		if !ok {
			continue
		}
		input := w.input(1)
		for _, c := range []struct {
			unit  string
			bytes bool
			count float64
		}{
			{"codepoints", false, want.codepoints},
			{"bytes", true, want.bytes},
		} {
			var err error
			got := testing.AllocsPerRun(3, func() {
				err = w.gen(input, c.bytes)
			})
			if err != nil {
				t.Fatalf("%s generated %s: %v", w.name, c.unit, err)
			}
			bound := c.count + max(16, c.count/100)
			if got > bound {
				t.Errorf("%s generated %s: %v allocations, bound %v (count %v + max(16, 1%%))", w.name, c.unit, got, bound, c.count)
			}
		}
	}
}
