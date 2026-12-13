package state_test

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// runKeyGrammar is a grammar whose run site, the repetition of element, is keyed by the variable s
// and restarts: on "x" n times and "y", each iteration of main walks the site again one position
// further, where the walk before it passed. The initial value of s is given by value.
func runKeyGrammar(element, value string) string {
	return fmt.Sprintf("var s string = %q\n@start\nrule main = ((%s)* \"y\" \"!\" / \"x\")* \"y\" $$\n", value, element)
}

// runKeyUnits returns the units of a parse of in by the grammar of element with s of length n.
func runKeyUnits(t *testing.T, element string, n int, in string, o engine.ParseOptions) uint64 {
	t.Helper()
	g, err := compiletest.Parse(runKeyGrammar(element, strings.Repeat("a", n)))
	if err != nil {
		t.Fatal(err)
	}
	prog, err := entry.Compile(g, entry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var units uint64
	o.ComputeReport = &units
	if _, err := prog.ParseWith("", in, o); err != nil {
		t.Fatalf("%s %q: %v", element, in, err)
	}
	return units
}

// TestRunKeyUnitsWhetherOrNotHot checks that the key of a walk of a run site keyed by the variables
// counts in every walk, whether or not the site keeps records (spec/runtime/parsing.md, Compute
// Units): the units that the bytes of s add to a parse are those of its key. When the element binds
// no variable of the key, every walk counts the key once, when it starts: on "x" n times and "y",
// main begins n+1 walks, so 6 more bytes in s add 6(n+1) units on every backend, with records off,
// with the site turning hot at once and at the default hot span. When the element binds s, a walk
// counts the key before each iteration after the minimum: with records off, the walk from position
// i makes n-i+1 iterations, so the bytes add 6(n+1)(n+2)/2 units, and the backends agree with each
// other with records on, where a record ends a walk before its iterations.
func TestRunKeyUnitsWhetherOrNotHot(t *testing.T) {
	t.Parallel()
	tunings := []struct {
		name string
		tune state.Tuning
	}{{"records off", state.Tuning{SkipOff: true}}, {"hot at once", state.Tuning{RunHot: 1}}, {"default", state.Tuning{}}}
	backends := []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative}
	for _, n := range []int{3, 70} {
		in := strings.Repeat("x", n) + "y"
		for _, tc := range []struct {
			element string
			binds   bool
		}{{`"x" { s != "" }`, false}, {`"x" { s := s }`, true}} {
			for _, tn := range tunings {
				var first uint64
				for i, b := range backends {
					o := engine.ParseOptions{Backend: b, Tune: tn.tune}
					d := runKeyUnits(t, tc.element, 8, in, o) - runKeyUnits(t, tc.element, 2, in, o)
					want := uint64(6 * (n + 1))
					if tc.binds {
						want = uint64(6 * (n + 1) * (n + 2) / 2)
					}
					switch {
					case !tc.binds || tn.tune.SkipOff:
						if d != want {
							t.Errorf("%s, n=%d, %s, %v: the key adds %d units, want %d", tc.element, n, tn.name, b, d, want)
						}
					case i == 0:
						first = d
					case d != first:
						t.Errorf("%s, n=%d, %s: the key adds %d units on %v and %d on %v", tc.element, n, tn.name, d, b, first, backends[0])
					}
				}
			}
		}
	}
}

// TestRunKeySiteTurnsHot checks that the run site of TestRunKeyUnitsWhetherOrNotHot turns hot with
// a short hot span, so that the test compares walks that keep records with walks that do not.
func TestRunKeySiteTurnsHot(t *testing.T) {
	t.Parallel()
	for _, element := range []string{`"x" { s != "" }`, `"x" { s := s }`} {
		tune := state.Tuning{RunHot: 1, Stats: &state.HotStats{}}
		runKeyUnits(t, element, 2, strings.Repeat("x", 10)+"y", engine.ParseOptions{Backend: engine.Closure, Tune: tune})
		if tune.Stats.RunHotTurns.Load() == 0 {
			t.Errorf("%s: the run site never turned hot", element)
		}
	}
}

// k2 is a grammar whose run site, the repetition in E, is keyed by the variable s, which its element
// reads and does not bind, inside a lookahead that each item evaluates once.
const k2 = `var s string = "abcdefghij"
@start
rule main = (I ",")* !.
rule I = { s := "abcdefghij" } &E [xy]+
rule E = ("x" { len(s) > 0 })* "y"
`

// TestRunKeyUnitsOfColdWalks checks the units of k2 on "xxy," n times, where the site never turns
// hot: each walk counts the key once, 11 units for the variable and the ten bytes of its value
// (spec/runtime/parsing.md, Compute Units), on every backend, and the first parse of a Document
// counts at most what the parse from scratch does. The site is walked n+1 times: once by each item,
// and once more, without an iteration, by the item that main tries at the end of the input.
func TestRunKeyUnitsOfColdWalks(t *testing.T) {
	t.Parallel()
	g, err := compiletest.Parse(k2)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := entry.Compile(g, entry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		n    int
		want uint64
	}{{1, 32 + 2*11}, {10, 293 + 11*11}, {100, 2903 + 101*11}} {
		in := strings.Repeat("xxy,", tc.n)
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			var fresh, doc uint64
			if _, err := prog.ParseWith("", in, engine.ParseOptions{Backend: b, ComputeReport: &fresh}); err != nil {
				t.Fatal(err)
			}
			if fresh != tc.want {
				t.Errorf("n=%d, %v: %d units, want %d", tc.n, b, fresh, tc.want)
			}
			d, err := prog.NewDocumentWith("main", in, engine.ParseOptions{Backend: b, ComputeReport: &doc})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); err != nil {
				t.Fatal(err)
			}
			if doc == 0 || doc > fresh {
				t.Errorf("n=%d, %v: the first parse of a Document counts %d units, the parse from scratch %d", tc.n, b, doc, fresh)
			}
		}
	}
}
