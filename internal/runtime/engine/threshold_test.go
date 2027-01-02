package engine

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// engineBackends are the backends of the engine, which run the threshold policy alike.
var engineBackends = []Backend{Closure, Bytecode, BytecodeIterative}

// thresholdParse parses input from the first rule of prog on the backend b in the unit and returns
// the tree, the error, the compute units and the number of threshold entries that the parse stored.
func thresholdParse(t *testing.T, prog *Program, input string, b Backend, unit sxirinput.PositionUnit) (tree, msg string, units uint64, stores int64) {
	t.Helper()
	return thresholdParseTuned(t, prog, input, b, unit, state.Tuning{})
}

// thresholdParseTuned is thresholdParse with the tuning tune. The reference build without budget controls
// counts no units.
func thresholdParseTuned(t *testing.T, prog *Program, input string, b Backend, unit sxirinput.PositionUnit, tune state.Tuning) (tree, msg string, units uint64, stores int64) {
	t.Helper()
	stats := new(state.HotStats)
	tune.Stats = stats
	o := ParseOptions{Backend: b, Unit: unit, Tune: tune}
	if state.BudgetControlsEnabled {
		o.ComputeReport = &units
	}
	n, err := prog.ParseWith("main", input, o)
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

// TestThresholdTestsConsumedInput parses inputs whose evaluation of w ends a repetition or the skip of a
// #recover 20 units or more after its start. One that consumed no input is no test of the threshold policy:
// the evaluation stores no entry. One that consumed input makes it long, also where the repetition then fails
// its minimum or by a cut. The trees, errors and compute units are the same on every backend of the engine.
func TestThresholdTestsConsumedInput(t *testing.T) {
	t.Parallel()
	const lit = `"aaaaaaaaaaaaaaaaaaaa" `
	for _, c := range []struct {
		body, tail string
		stores     int64
	}{
		{lit + `(("b" "q") #recover(skip="c"*))`, "z", 0},
		{lit + `(("b" "q") #recover(skip=[c]*))`, "z", 0},
		{lit + `(("b" "q") #recover(skip="c"?))`, "z", 0},
		{lit + `(("b" "q") #recover(skip=""))`, "z", 0},
		{lit + `(("b" "q") #recover(skip=&"z"))`, "z", 0},
		{lit + `(("b" "q") #recover(skip="c"*))`, "cz", 1},
		{lit + `(("b" "q") #recover(skip=[c]*))`, "cz", 1},
		{lit + `(("b" "q") #recover(skip="c"?))`, "cz", 1},
		{lit + `("c" @error("a c"))*`, "z", 0},
		{lit + `("c" @error("a c"))+`, "z", 0},
		{lit + `("c"?)*`, "z", 0},
		{lit + `(!"q" "c"?)*`, "z", 0},
		{lit + `("c" "d")*`, "cz", 0},
		{lit + `("c" #cut "d")*`, "cz", 0},
		{lit + `x:("c" @error("a c"))*`, "z", 0},
		{lit + `x:("c" @error("a c"))*`, "cz", 1},
		{`("a" @error("an a")) #repeat(30,)`, "z", 1},
		{`x:("a" @error("an a")) #repeat(30,)`, "z", 1},
		{`(x:"a" "b"?) #repeat(30,)`, "z", 1},
		{`("a" #cut "a")*`, "az", 1},
	} {
		prog := mustCompile(t, `
rule main = (w "x" / w "y" / w "z" / [ac]* "z") $$
rule w = `+c.body+"\n")
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			var first string
			for _, b := range engineBackends {
				tree, msg, units, stores := thresholdParse(t, prog, strings.Repeat("a", 20)+c.tail, b, unit)
				if stores != c.stores {
					t.Errorf("%s, %v, %v, %q: %d threshold entries stored, want %d", c.body, b, unit, c.tail, stores, c.stores)
				}
				got := fmt.Sprintf("%s | %s | %d units", tree, msg, units)
				if first == "" {
					first = got
				} else if got != first {
					t.Errorf("%s, %v, %v, %q:\n %s\nthe closure backend:\n %s", c.body, b, unit, c.tail, got, first)
				}
			}
		}
	}
}

// TestThresholdNest checks the nest of design record 097: every level of e calls r at one start, and
// the units for each character stay the same as the nest deepens. A threshold rule and its value-free
// twin store one entry for all the levels, and a rule covered by records stores none.
func TestThresholdNest(t *testing.T) {
	t.Parallel()
	for _, r := range []struct {
		name, body string
		stores     int64
	}{
		{"a list with a minimum", `("a" / "-")+`, 1},
		{"a nested repetition", `([a-y]+ / "-" [a-y])*`, 0},
		{"a nested repetition in an #atomic", `(([a-y]+ / "-" [a-y])+) #atomic`, 0},
	} {
		prog := mustCompile(t, "\nrule main = e $$\nrule e = \"(\" e? (r \")\")?\nrule r = "+r.body+"\n")
		rec, err := prog.Recognizer()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []struct {
			name string
			prog *Program
		}{{"tree", prog}, {"recognizer", rec}} {
			for _, b := range engineBackends {
				var per []float64
				for _, k := range []int{100, 400} {
					input := strings.Repeat("(", k) + strings.Repeat("a", 4*k)
					_, _, units, stores := thresholdParse(t, p.prog, input, b, sxirinput.CodePoints)
					if stores != r.stores {
						t.Errorf("%s, %s, %v, %d levels: %d threshold entries stored, want %d", r.name, p.name, b, k, stores, r.stores)
					}
					per = append(per, float64(units)/float64(len(input)))
				}
				if per[1] > per[0]*1.05 {
					t.Errorf("%s, %s, %v: %.2f units for each character at 100 levels, %.2f at 400", r.name, p.name, b, per[0], per[1])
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

// TestThresholdKindsOfParse checks the parses that keep no threshold entry: a Document, which
// memoizes a threshold rule at every call; a parse that inserts missing tokens; and a stream at the
// top call of its start rule. The same texts store entries in a parse from scratch, and a stream
// stores those of the threshold rules that its start rule's elements call.
func TestThresholdKindsOfParse(t *testing.T) {
	t.Parallel()
	const src = `
rule main = (w "x" / w "y" / w ";" #missing)* $$
rule w = ("a" @error("an a"))*
`
	prog := mustCompile(t, src)
	text := strings.Repeat("a", 40) + ";" + strings.Repeat("a", 20) + "y"
	for _, b := range engineBackends {
		stores := func(o ParseOptions, document bool) int64 {
			stats := new(state.HotStats)
			o.Backend, o.Tune = b, state.Tuning{Stats: stats}
			var err error
			if document {
				d, derr := prog.NewDocumentWith("main", text, o)
				if derr != nil {
					t.Fatal(derr)
				}
				_, err = d.ParseWith(o)
			} else {
				_, err = prog.ParseWith("main", text, o)
			}
			// The parse that inserts a token reports it as its error.
			if err != nil && o.MissingTokens == 0 {
				t.Fatalf("%v: %v", b, err)
			}
			return stats.ThresholdStores.Load()
		}
		if got := stores(ParseOptions{}, false); got != 2 {
			t.Errorf("%v: a parse from scratch stored %d threshold entries, want 2", b, got)
		}
		if got := stores(ParseOptions{}, true); got != 0 {
			t.Errorf("%v: a Document parse stored %d threshold entries, want none", b, got)
		}
		if got := stores(ParseOptions{MissingTokens: 1}, false); got != 0 {
			t.Errorf("%v: a parse that inserts missing tokens stored %d threshold entries, want none", b, got)
		}
	}
	// A stream: the start rule calls no rule, so it is a threshold rule, and its top call stores
	// nothing however far its repetition goes; the same rule called by another start rule stores.
	const streamSrc = `
rule main = ([a-c] ";" @error("an item"))* #stream
rule outer = (main "x" / main "y" / main "z") $$
`
	sprog := mustCompile(t, streamSrc)
	items := strings.Repeat("a;", 30)
	for _, b := range engineBackends {
		stats := new(state.HotStats)
		o := ParseOptions{Backend: b, Tune: state.Tuning{Stats: stats}}
		if err := sprog.ParseStreamWith("main", strings.NewReader(items), func(value.Node) error { return nil }, o); err != nil {
			t.Fatalf("%v: stream: %v", b, err)
		}
		if got := stats.ThresholdStores.Load(); got != 0 {
			t.Errorf("%v: a stream stored %d threshold entries at the top call of its start rule, want none", b, got)
		}
		stats = new(state.HotStats)
		o.Tune = state.Tuning{Stats: stats}
		if _, err := sprog.ParseWith("outer", items+"z", o); err != nil {
			t.Fatalf("%v: %v", b, err)
		}
		if got := stats.ThresholdStores.Load(); got != 1 {
			t.Errorf("%v: a parse that calls the rule three times at one start stored %d threshold entries, want 1", b, got)
		}
	}
}

// TestThresholdPrefixWithoutOperand checks that the application of a prefix operator makes an evaluation
// long whether or not its operand then succeeds. In the grammar, every level of a nest calls the
// Operators Rule u at one start, on a run of the operator that no operand follows, so each evaluation
// applies the whole run and fails. The first one stores its failure, and the units for each character
// do not grow with the nest. A rule that tested the position only after an operand succeeded would
// never find these evaluations long, since no operand succeeds in them, and the parse would be the one
// of the control, which keeps no threshold entry: each level applies the run again.
func TestThresholdPrefixWithoutOperand(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `
rule main = e $$
rule e = "(" e? (u ")")?
rule u = #operators {
    operand "a"
    level { prefix "-" }
}
`)
	for _, b := range engineBackends {
		perChar := func(levels int, tune state.Tuning) (float64, int64) {
			in := strings.Repeat("(", levels) + strings.Repeat("-", 2*levels)
			_, _, units, stores := thresholdParseTuned(t, prog, in, b, sxirinput.CodePoints, tune)
			return float64(units) / float64(len(in)), stores
		}
		few, stores := perChar(50, state.Tuning{})
		many, _ := perChar(200, state.Tuning{})
		if stores != 1 {
			t.Errorf("%v: %d threshold entries stored, want 1", b, stores)
		}
		if many > few*1.05 {
			t.Errorf("%v: %.2f units for each character at 50 levels, %.2f at 200: want no growth", b, few, many)
		}
		off := state.Tuning{ThresholdOff: true}
		offFew, _ := perChar(50, off)
		offMany, _ := perChar(200, off)
		if offMany < offFew*2 {
			t.Errorf("%v: without entries %.2f units for each character at 50 levels and %.2f at 200: want growth, or the test shows nothing", b, offFew, offMany)
		}
	}
}
