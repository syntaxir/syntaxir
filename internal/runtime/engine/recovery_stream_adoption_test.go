//go:build !sxir_budget_controls_reference

package engine_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

// adoptionGrammar has elements that recover by a skip after statements whose alternatives read the
// same name: call and assign call the memoized rule name, and lone calls w, whose repetition is a
// scan site, so that the site records its walks only once two of them overlap.
const adoptionGrammar = `@start
rule prog = block* #stream $$
rule block = "{" item* "}"
rule item = stmt #recover(skip=[^;]* ";")
rule stmt = call / assign / lone
rule call = name "(" expr ")" ";"
rule assign = name "=" expr ";"
rule lone = w "?" ";"
rule name = w "_"?
rule w = [a-z]+
rule expr = term ("+" term)*
rule term = name / [0-9]+`

// TestStreamRecoveryAdoptsWithinUnits checks that the recovery pass of a stream that reads the strict
// memo returns what a pass with a memo of its own returns (state.PassStreamFreshMemo) and counts no
// more units. In the first input the strict pass fails inside the first element, after it stored name
// at 1; a pass that took that entry would walk the site of w there once, not twice, and leave it
// without records, so that the long name after the recovered statement, where the strict memo holds
// nothing, would be walked twice.
func TestStreamRecoveryAdoptsWithinUnits(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(adoptionGrammar, "prog")
	if err != nil {
		t.Fatal(err)
	}
	long := func(n int) string { return strings.Repeat("b", n) + "?;" }
	first := strings.Repeat("a", 24) + "?;"
	for _, input := range []string{
		"{" + first + "x=;" + long(1000) + "}",
		"{x=1;}{" + first + "x=;" + long(1000) + "}{y(2);}",
		"{" + first + "x=;" + long(10) + "}",
		"{x=a+b+1;y=;}{z(c);}",
	} {
		for _, inserting := range []bool{false, true} {
			opts := []engine.ParseOption{engine.WithExpectations()}
			if inserting {
				opts = recovering
			}
			for _, b := range streamBackends {
				q := p.OnBackend(b)
				fresh := q.WithTuning(state.Tuning{PassMut: state.PassStreamFreshMemo})
				var shared, own uint64
				got := streamed(q, input, withUnits(&shared, opts)...)
				want := streamed(fresh, input, withUnits(&own, opts)...)
				if !got.equal(want) || got.err == "" {
					t.Errorf("%v %.40q: %v, with a memo of its own %v", b, input, got, want)
				}
				if shared > own {
					t.Errorf("%v %.40q, inserting %v: %d units, with a memo of its own %d", b, input, inserting, shared, own)
				}
			}
		}
	}
}

// keyedStream is keyedGrammar(40) with the items in the elements of a #stream repetition, which calls
// k with 40 values of a variable at each position of an item.
var keyedStream = strings.Replace(keyedGrammar(40), "rule main = item* $$",
	"rule main = block* #stream $$\nrule block = \"{\" item* \"}\"", 1)

// streamAdoptionCases reach the recovery pass inside an element: the first two before any commit
// point, and the last after one, where the pass resumes and the strict entries of the first element
// are gone.
var streamAdoptionCases = []adoptionCase{
	streamWalkCase,
	{"40 values of a variable in a stream", keyedStream, "{a1;b2;c3;1;d4;}", -1},
	{"40 values of a variable after a commit", keyedStream, "{e5;}{a1;b2;c3;1;d4;}{f6;}", -1},
}

// streamTakesMore holds, by the name of a case, the strict results that the recovery pass of a stream
// takes beyond those that the string parse takes, 0 for a case not in it. The first call of a rule at a
// position leaves no result in an ordinary parse until the repeated calls of the rule exceed a
// sixteenth of its calls, while a stream stores the result of every evaluation
// (spec/runtime/parsing.md#memoization). The second call of k repeats the first, so the difference is
// one call: k at 1 with v "0", its first call. In the case after a commit that call lies in the
// element before the commit point, of which neither recovery pass takes a result.
var streamTakesMore = map[string]int{"40 values of a variable in a stream": 1}

// TestStreamRecoveryAdoptionExact checks what TestRecoveryAdoptionExact checks, for a stream too: its
// recovery pass takes the strict entries of the adoptable rules only, as that of the batch parse
// does, and is the pass that reads none, but for the units of the evaluations it did not make.
func TestStreamRecoveryAdoptionExact(t *testing.T) {
	t.Parallel()
	for _, c := range streamAdoptionCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			compiled, err := compileTestSource(c.grammar, "")
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range adoptionDiffsOf(t, compiled, c, 0, streamEntries) {
				t.Error(d)
			}
		})
	}
}

// TestStreamRecoveryAdoptionMutant checks that a stream whose recovery pass takes the strict entries
// of every rule (ShareEveryRule) does not pass the check of TestStreamRecoveryAdoptionExact.
func TestStreamRecoveryAdoptionMutant(t *testing.T) {
	t.Parallel()
	compiled, err := compileTestSource(streamWalkCase.grammar, "")
	if err != nil {
		t.Fatal(err)
	}
	stream := streamEntries[len(streamEntries)-1:]
	if diffs := adoptionDiffsOf(t, compiled, streamWalkCase, state.ShareEveryRule, stream); len(diffs) == 0 {
		t.Fatal("the mutant is not caught")
	}
}

// TestStreamRecoveryAdoptionLongChain checks that the recovery pass of a stream finds a strict entry
// however many entries the position holds, as TestRecoveryAdoptionLongChain does for a batch parse.
func TestStreamRecoveryAdoptionLongChain(t *testing.T) {
	t.Parallel()
	compiled, err := compileTestSource(keyedStream, "")
	if err != nil {
		t.Fatal(err)
	}
	stream := streamEntries[len(streamEntries)-1]
	for _, c := range streamAdoptionCases[1:] {
		for _, b := range streamBackends {
			p := compiled.OnBackend(b)
			got := runAdoption(p, stream, c.input, state.Tuning{ShareMeasure: true})
			cut := runAdoption(p, stream, c.input, state.Tuning{ShareMeasure: true, ShareMut: state.ShareScanBound})
			// The second and third items of the element in error each take the 40 results of their position.
			if got.stats.Taken < 80 {
				t.Errorf("%s, %v: %d evaluations replaced, want at least 80", c.name, b, got.stats.Taken)
			}
			if cut.stats.Taken >= got.stats.Taken || cut.stats.Replaced >= got.stats.Replaced {
				t.Errorf("%s, %v: the mutant replaces %d evaluations of %d units, no fewer than %d of %d", c.name, b, cut.stats.Taken, cut.stats.Replaced, got.stats.Taken, got.stats.Replaced)
			}
		}
	}
}
