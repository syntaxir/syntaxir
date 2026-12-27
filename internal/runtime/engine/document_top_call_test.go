//go:build !sxir_budget_controls_reference

package engine

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
)

// TestDocumentTopCallUnits checks that the call that a Document parse makes of a recursive start rule
// walks its #stream repetition outside the run site, as in every entry point
// (spec/runtime/parsing.md#run-sites), where the nested calls of the rule turned the site hot: in the
// first parse, whether the Document can resume the repetition or, as its element reads a variable,
// cannot, the start call calls every element itself, and the units are the same with recovery on and off
// and on every backend. After an edit the start call still reuses the elements of a repetition that it
// can resume.
func TestDocumentTopCallUnits(t *testing.T) {
	t.Parallel()
	const n = 40 // more than the least number of elements that a Document records a run of, 16
	for _, c := range []struct {
		name, grammar string
		resumes       bool
	}{
		{"resumed", `@start
rule main = ("a" main "!")? xs:item* #stream $$
rule item = "a" ";"? / ("b" ";") #recover(skip=[^;]* ";")`, true},
		{"not resumed", `var k int = 0
@start
rule main = ("a" main "!")? xs:item* #stream $$
rule item = part {k == 0}
rule part = "a" ";"? / ("b" ";") #recover(skip=[^;]* ";")`, false},
	} {
		prog := mustCompile(t, c.grammar)
		var want [2]uint64
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			for _, off := range []bool{false, true} {
				stats := new(state.HotStats)
				var units [2]uint64
				elements, reused := 0, 0
				o := ParseOptions{Backend: b, NoRecovery: off, Tune: state.Tuning{RunHot: 1, Stats: stats}}
				o.Trace = func(e TraceEvent) {
					switch {
					case e.Kind != TraceExit:
					case e.Rule == "item" && e.Depth == 2 && e.Matched:
						elements++
					case e.Rule == "main" && e.Depth == 1:
						reused = e.ReusedElements
					}
				}
				var count runtime.ComputeReport
				o.ComputeReport = &count
				d, err := prog.NewDocumentWith("main", strings.Repeat("a", n), o)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.Parse(); err != nil {
					t.Fatal(err)
				}
				units[0] = count.Units
				if elements != n {
					t.Errorf("%s, %v, recovery off %v: the start call called %d elements, want %d", c.name, b, off, elements, n)
				}
				if !c.resumes && stats.RunHotTurns.Load() == 0 {
					t.Errorf("%s, %v, recovery off %v: no walk turned the site hot", c.name, b, off)
				}
				if err := d.Edit(n, n, ";a"); err != nil {
					t.Fatal(err)
				}
				if _, err := d.Parse(); err != nil {
					t.Fatal(err)
				}
				units[1] = count.Units
				// The start call reuses every element but the last, which examined the end of the text,
				// where the edit is; the nested calls resume runs of their own.
				if c.resumes && reused < n-1 || !c.resumes && reused != 0 {
					t.Errorf("%s, %v, recovery off %v: the parse after the edit reused %d elements of %d", c.name, b, off, reused, n)
				}
				if want == ([2]uint64{}) {
					want = units
				} else if units != want {
					t.Errorf("%s, %v, recovery off %v: units %v, want those of the closure backend with recovery on, %v", c.name, b, off, units, want)
				}
			}
		}
	}
}
