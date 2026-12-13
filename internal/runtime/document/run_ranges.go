package document

import (
	"fmt"
	"slices"
	"strings"
)

// RunRanges renders the runs that the last parse of d recorded: for each run, in the order of its
// key, the key, then the start of each element and the input range [from, examined) that it
// examined. It is for the tests that hold the recorded runs of another backend to the engine's: the
// generated Go runtime renders its own runs the same way under the test tag sxir_feature_witness
// (libgo's WitnessRuns). The runs decide what the next parse reuses, and so do these ranges.
func (d *Document) RunRanges() string {
	lines := make([]string, 0, len(d.runs))
	for k, run := range d.runs {
		var b strings.Builder
		fmt.Fprintf(&b, "%v:", k)
		for i := range run.Elems.Len() {
			e := run.Elems.Range(i, 1)
			fmt.Fprintf(&b, " %d[%d,%d)", e.Start, e.From, e.Examined)
		}
		lines = append(lines, b.String())
	}
	slices.Sort(lines)
	return strings.Join(lines, "; ")
}
