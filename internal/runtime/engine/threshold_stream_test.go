package engine

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"syntaxir.dev/sxir/internal/runtime/state"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestThresholdStreamStartBelowTheWindow parses streams whose start rule is a threshold rule. Its top
// call keeps no threshold entry and begins no evaluation, but the repetition inside its element asks
// where it stops, also after the stream has dropped the input from the start of the parse on. A stream
// that arrives a byte at a time, whose window holds the least, delivers the elements, the error and the
// units of the one that arrives at once.
func TestThresholdStreamStartBelowTheWindow(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = (([a-c] / "é")+ ";" @error("an item"))* #stream $$`)
	for _, b := range engineBackends {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			for _, in := range []string{
				"", "ab;", strings.Repeat("ab;", 6), strings.Repeat("éa;", 9), strings.Repeat("é;", 40), strings.Repeat("ab;", 6) + "?",
				strings.Repeat("a", 20) + ";b;" + strings.Repeat("é", 20) + ";",
			} {
				parse := func(r io.Reader) (string, int) {
					var out strings.Builder
					var units uint64
					elements := 0
					o := ParseOptions{Backend: b, Unit: unit}
					if state.BudgetControlsEnabled {
						o.ComputeReport = &units
					}
					err := prog.ParseStreamWith("main", r, func(n value.Node) error {
						elements++
						fmt.Fprintln(&out, n)
						return nil
					}, o)
					fmt.Fprintf(&out, "%v units=%d", err, units)
					return out.String(), elements
				}
				whole, elements := parse(strings.NewReader(in))
				if slow, _ := parse(iotest.OneByteReader(strings.NewReader(in))); slow != whole {
					t.Errorf("%v %v %q: a byte at a time the stream gives\n%s\nwant\n%s", b, unit, in, slow, whole)
				}
				if want := strings.Count(in, ";"); elements != want {
					t.Errorf("%v %v %q: the stream delivers %d elements, want %d:\n%s", b, unit, in, elements, want, whole)
				}
			}
		}
	}
}
