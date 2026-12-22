package engine

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// engineBackends are the backends of the engine, which run the threshold policy alike.
var engineBackends = []Backend{Closure, Bytecode, BytecodeIterative}

// thresholdParse parses input from the first rule of prog on the backend b in the unit and returns
// the tree, the error, the compute units and the number of threshold entries that the parse stored.
func thresholdParse(t *testing.T, prog *Program, input string, b Backend, unit sxirinput.PositionUnit) (tree, msg string, units uint64, stores int64) {
	t.Helper()
	return thresholdParseTuned(t, prog, input, b, unit, state.Tuning{})
}

// thresholdParseTuned is thresholdParse with the tuning tune.
func thresholdParseTuned(t *testing.T, prog *Program, input string, b Backend, unit sxirinput.PositionUnit, tune state.Tuning) (tree, msg string, units uint64, stores int64) {
	t.Helper()
	stats := new(state.HotStats)
	tune.Stats = stats
	n, err := prog.ParseWith("main", input, ParseOptions{Backend: b, Unit: unit, ComputeReport: &units, Tune: tune})
	if err != nil {
		msg = err.Error()
	}
	if n.IsValid() {
		tree = n.String()
	}
	return tree, msg, units, stats.ThresholdStores.Load()
}

// thresholdGrammars are grammars whose rule w is a threshold rule that main calls three times at
// each of its starts, once for each alternative; over runs of a an evaluation of w is long from 16
// position units on.
var thresholdGrammars = []struct{ name, src, unit string }{
	{"repetition under an attribute", `
rule main = (w "x" / w "y" / w "z") $$
rule w = ("a" @error("an a"))*
`, "a"},
	{"repetition of two characters", `
rule main = (w "x" / w "y" / w "z") $$
rule w = ("ab" @error("a pair"))*
`, "ab"},
	{"repetition that fails its minimum", `
rule main = (w "x" / w "y" / "a"* "z") $$
rule w = ("a" @error("an a"))* "q"+
`, "a"},
	{"repetition inside a lookahead", `
rule main = (w "x" / w "y" / w "a"* "z") $$
rule w = &(("a" @error("an a"))* "z")
`, "a"},
	{"action", `
rule main = (w "x" / w "y" / w "z") $$
rule w string = x:("a" @error("an a"))* => "w"
`, "a"},
	{"recovery", `
rule main = (w "x" / w "y" / w "z") $$
rule w = "q" #recover(skip=[a]+)
`, "a"},
	{"multi-byte characters", `
rule main = (w "x" / w "y" / w "z") $$
rule w = ("é" @error("an e"))*
`, "é"},
	{"astral characters", `
rule main = (w "x" / w "y" / w "z") $$
rule w = ("😀" @error("a face"))*
`, "😀"},
}

// TestThresholdStoresLongEvaluations parses runs just below, at and above the threshold: an
// evaluation of a threshold rule stores exactly when it is long, and then once for the three calls at
// its start, and the trees, errors and compute units are the same on every backend of the engine.
func TestThresholdStoresLongEvaluations(t *testing.T) {
	t.Parallel()
	for _, g := range thresholdGrammars {
		prog := mustCompile(t, g.src)
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			per := 1
			if unit == sxirinput.Bytes {
				per = len(g.unit)
			} else {
				per = len([]rune(g.unit))
			}
			for _, reps := range []int{0, 1, (15) / per, (15)/per + 1, (16)/per + 1, 40} {
				for _, tail := range []string{"z", "?"} {
					input := strings.Repeat(g.unit, reps) + tail
					want := int64(0)
					if reps*per >= 16 {
						want = 1
					}
					var first string
					for _, b := range engineBackends {
						tree, msg, units, stores := thresholdParse(t, prog, input, b, unit)
						if stores != want {
							t.Errorf("%s, %v, %v, %d repetitions and %q: %d threshold entries stored, want %d", g.name, b, unit, reps, tail, stores, want)
						}
						got := fmt.Sprintf("%s | %s | %d units", tree, msg, units)
						if first == "" {
							first = got
						} else if got != first {
							t.Errorf("%s, %v, %v, %d repetitions and %q:\n %s\nthe closure backend:\n %s", g.name, b, unit, reps, tail, got, first)
						}
					}
				}
			}
		}
	}
}

// emptyIterationGrammars are grammars whose threshold rule w advances 18 position units with
// literals and then repeats an element that can match nothing. A repetition makes an evaluation long
// only if it consumed input, so over an input where the element matches nothing the evaluation is not
// long although the repetition ends past the threshold, and where the element matches once it is.
var emptyIterationGrammars = []struct{ name, src string }{
	{"optional element", `
rule main = (w "x" / w "y" / w "z") $$
rule w = "aaaaaaaaaaaaaaaaaa" ("b"? @error("a b"))*
`},
	{"lookahead element", `
rule main = (w "x" / w "y" / w "b"* "z") $$
rule w = "aaaaaaaaaaaaaaaaaa" (&"b" @error("a b"))*
`},
	{"element that fails", `
rule main = (w "x" / w "y" / w "z") $$
rule w = "aaaaaaaaaaaaaaaaaa" ("b" @error("a b"))*
`},
}

// TestThresholdEmptyIterations pins the repetition past the threshold whose only iteration is empty or
// fails: it stores no threshold entry, and one that consumed input stores one, with the records of
// sites on and off, on every backend of the engine, which give the same trees, errors and units.
func TestThresholdEmptyIterations(t *testing.T) {
	t.Parallel()
	for _, g := range emptyIterationGrammars {
		prog := mustCompile(t, g.src)
		for _, c := range []struct {
			input string
			want  int64
		}{{strings.Repeat("a", 18) + "z", 0}, {strings.Repeat("a", 18) + "?", 0}, {strings.Repeat("a", 18) + "bz", 1}, {strings.Repeat("a", 18) + "b?", 1}} {
			want := c.want
			if g.name == "lookahead element" {
				want = 0 // the element consumes nothing
			}
			for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
				var first string
				for _, off := range []bool{false, true} {
					for _, b := range engineBackends {
						tree, msg, units, stores := thresholdParseTuned(t, prog, c.input, b, unit, state.Tuning{SkipOff: off})
						if stores != want {
							t.Errorf("%s, %v, %v, records off %t, %q: %d threshold entries stored, want %d", g.name, b, unit, off, c.input, stores, want)
						}
						got := fmt.Sprintf("%s | %s | %d units", tree, msg, units)
						if first == "" {
							first = got
						} else if got != first {
							t.Errorf("%s, %v, %v, records off %t, %q:\n %s\nthe closure backend with records:\n %s", g.name, b, unit, off, c.input, got, first)
						}
					}
				}
			}
		}
	}
}
