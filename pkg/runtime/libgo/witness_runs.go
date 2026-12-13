//go:build sxir_feature_witness

package libgo

import (
	"fmt"
	"slices"
	"strings"
)

// WitnessRuns renders the runs that the last Node parse of d recorded as the engine's
// Document.RunRanges does: for each run, in the order of its key, the key, then the start of each
// element and the input range [from, examined) that it examined. Only builds with the test tag
// sxir_feature_witness declare it, for the tests that hold the recorded runs to the engine's, so it
// is not part of the protocol.
func (d *Document) WitnessRuns() string {
	runs := d.State.runs
	lines := make([]string, 0, len(runs))
	for k, run := range runs {
		var b strings.Builder
		fmt.Fprintf(&b, "%v:", k)
		for i := range run.elems.Len() {
			e := run.elems.Range(i, 1)
			fmt.Fprintf(&b, " %d[%d,%d)", e.Start, e.From, e.Examined)
		}
		lines = append(lines, b.String())
	}
	slices.Sort(lines)
	return strings.Join(lines, "; ")
}
