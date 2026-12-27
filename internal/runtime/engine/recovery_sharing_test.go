//go:build !sxir_budget_controls_reference

package engine_test

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
)

// The tests of the entries that the strict pass of a batch parse hands to its recovery pass
// (spec/proofs/strict-first.md, (D3) and Lemma 2): the recovery pass answers the calls of
// pass-independent rules from the strict pass's entries, as memo hits, which changes its units and
// nothing else, and the entries stay counted in the memory of the parse. The checks run on every
// backend of the engine, under the mutants of the hand-off (state.Tuning.ShareMut), which they must
// catch.

// sharingBackends are the backends that the hand-off runs on.
var sharingBackends = []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative}

// sharingDiffs returns the differences between the parse with recovery enabled with the hand-off
// under the setting mut and the parse whose recovery pass starts with an empty memo (ShareOff), for
// each backend and entry point: they must return the same value and errors, a parse whose strict
// pass succeeds the same units, and any other parse no more units. It reports in lower how many
// parses counted fewer units with the hand-off.
func sharingDiffs(t *testing.T, c recoveryCase, mut int) (diffs []string, checked, lower int) {
	t.Helper()
	compiled, err := compileTestSource(c.grammar, c.start)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range sharingBackends {
		p := compiled.OnBackend(b)
		shared := p.WithTuning(state.Tuning{ShareMut: mut})
		fresh := p.WithTuning(state.Tuning{ShareMut: state.ShareOff})
		for _, input := range c.inputs {
			for _, e := range passEntries {
				strict := e.run(p, input, append(recovering, engine.WithoutRecovery())...)
				want := e.run(fresh, input, recovering...)
				got := e.run(shared, input, recovering...)
				checked++
				where := fmt.Sprintf("%s %v %s %q", c.name, b, e.name, input)
				switch {
				case !got.sameResult(want):
					diffs = append(diffs, fmt.Sprintf("%s: got %v, without the hand-off %v", where, got, want))
				case strict.err == "" && got.units != want.units:
					diffs = append(diffs, fmt.Sprintf("%s: a valid input counts %d units, without the hand-off %d", where, got.units, want.units))
				case got.units > want.units:
					diffs = append(diffs, fmt.Sprintf("%s: %d units, more than %d without the hand-off", where, got.units, want.units))
				case got.units < want.units:
					lower++
				}
			}
		}
	}
	return diffs, checked, lower
}

// spineCase is a statement spine: the rule of an item recovers, and the statements, their names
// and their expressions reach no #recover and no #missing. Each statement tries a call before an
// assignment, so the strict pass calls the name of each statement twice and memoizes it, and each
// item is called twice, so the strict pass memoizes the items too, whose entries the hand-off drops.
var spineCase = recoveryCase{"spine", `
rule prog = (item "!" / item)* $$
rule item = stmt #recover(skip=[^;]* ";")
rule stmt = call / assign
rule call = name "(" expr ")" ";"
rule assign = name "=" expr ";"
rule name = letter+
rule letter = [a-z]
rule expr = term ("+" term)*
rule term = name / [0-9]+
`, "prog", []string{"a=1;b=c+2;d=e;f=g+h+1;x=;", "a=1;b(2);c=d+e;)", "a=1;b=2;"}}

// TestRecoverySharingOutcomes checks that the hand-off changes no outcome: over R1 to R3 and the
// spine, the parse with the hand-off returns the value and errors of the parse without it, the same
// units on valid inputs, and no more units on invalid ones. The units are lower on the invalid
// inputs of the spine, whose recovery pass reads the strict pass's entries.
func TestRecoverySharingOutcomes(t *testing.T) {
	t.Parallel()
	cases := append(append(append(corpusCases(t, true), corpusCases(t, false)...), r1Cases...), r3Cases...)
	cases = append(cases, spineCase)
	total, lower := 0, 0
	for _, c := range cases {
		diffs, checked, l := sharingDiffs(t, c, 0)
		for _, d := range diffs {
			t.Error(d)
		}
		total, lower = total+checked, lower+l
	}
	t.Logf("%d parses, %d with fewer units", total, lower)
	if _, _, l := sharingDiffs(t, spineCase, 0); l == 0 {
		t.Error("the hand-off lowers the units of no parse of the spine")
	}
}

// TestRecoverySharingMemory checks that the entries handed to the recovery pass stay counted in the
// memory of the parse, and that the others are released: with the hand-off, the memory count at the
// start of the recovery pass is above that without it, and below that at the end of the strict
// pass, whose table held the entries of the pass-dependent rules too.
func TestRecoverySharingMemory(t *testing.T) {
	t.Parallel()
	compiled, err := compileTestSource(spineCase.grammar, spineCase.start)
	if err != nil {
		t.Fatal(err)
	}
	input := spineCase.inputs[0]
	limits := engine.Use(runtime.WithLimits(runtime.Limits{Memory: 1 << 30}))
	for _, b := range sharingBackends {
		p := compiled.OnBackend(b)
		var on, off state.HandoffStats
		if _, err := p.WithTuning(state.Tuning{Handoff: &on}).Parse(input, append(recovering, limits)...); !isSyntaxErrors(err) {
			t.Fatalf("%v: %v", b, err)
		}
		if _, err := p.WithTuning(state.Tuning{Handoff: &off, ShareMut: state.ShareOff}).Parse(input, append(recovering, limits)...); !isSyntaxErrors(err) {
			t.Fatalf("%v: %v", b, err)
		}
		t.Logf("%v: with the hand-off %+v, without %+v", b, on, off)
		if on.Handed == 0 || on.Dropped == 0 {
			t.Errorf("%v: %d entries handed and %d dropped, want both", b, on.Handed, on.Dropped)
		}
		if on.Recovery <= off.Recovery {
			t.Errorf("%v: the handed entries are not counted: %d bytes, %d without them", b, on.Recovery, off.Recovery)
		}
		if on.Recovery >= on.Strict {
			t.Errorf("%v: nothing is released: %d bytes at the start of the recovery pass, %d at the end of the strict pass", b, on.Recovery, on.Strict)
		}
	}
}

// TestRecoverySharingMemoryAgrees checks that every backend hands the same entries to a recovery pass
// that inserts missing tokens, and counts the same memory for them, in a parse and in a recognition.
// The strict pass stores entries of the rules item, stmt and call too, which reach the #missing
// literal, so that a backend that links the rules of such a pass as those of one that does not insert
// hands more.
func TestRecoverySharingMemoryAgrees(t *testing.T) {
	t.Parallel()
	compiled, err := compileTestSource(`
rule prog = (item "!" / item)* $$
rule item = stmt / stmt "?"
rule stmt = call "," / call
rule call = name "(" name ")" #missing ";" / name "=" name ";"
rule name = letter digit
rule letter = [a-z]
rule digit = [0-9]
`, "prog")
	if err != nil {
		t.Fatal(err)
	}
	limits := engine.Use(runtime.WithLimits(runtime.Limits{Memory: 1 << 30}))
	const input = "a1=b1;c2(d2);e3=f3;g4(h4;i5=j5;"
	for _, e := range passEntries {
		if e.name != "parse" && e.name != "recognize" {
			continue
		}
		// handed returns the number of entries that the backend b hands and the bytes that they count.
		handed := func(b engine.Backend) (int, uint64) {
			var on, off state.HandoffStats
			p := compiled.OnBackend(b)
			for _, tune := range []state.Tuning{{Handoff: &on}, {Handoff: &off, ShareMut: state.ShareOff}} {
				if out := e.run(p.WithTuning(tune), input, append(recovering, limits)...); !out.recovered {
					t.Fatalf("%v, %s: %v, want the recovered parse", b, e.name, out)
				}
			}
			return on.Handed, on.Recovery - off.Recovery
		}
		entries, bytes := handed(engine.Closure)
		if entries == 0 || bytes == 0 {
			t.Errorf("%s: the closure backend hands %d entries of %d bytes, want some", e.name, entries, bytes)
		}
		for _, b := range sharingBackends[1:] {
			if n, m := handed(b); n != entries || m != bytes {
				t.Errorf("%v, %s: %d entries of %d bytes handed, on the closure backend %d of %d", b, e.name, n, m, entries, bytes)
			}
		}
	}
}

// sharingMutants are grammars on which a broken hand-off changes an outcome: an entry of a rule that
// reaches a #recover answers the recovery pass with the strict failure, and a result that read a
// seed answers a call in another context.
//
// No mutant decides pass-independence by the strict analysis's proofs of success instead of the
// recovery analysis's, because the two give every rule the same bit. Suppose that each #recover
// reachable from a rule has a body that the strict analysis proves always succeeds, and that the
// recovery analysis does not prove one of them, X. The body of X then calls, before it consumes
// input, a rule c that the recovery analysis puts on a cycle of left calls and the strict analysis
// on none, so the cycle of c passes through the skip of a #recover X'. The left calls from c to X'
// are calls of the strict analysis too, and X' is reachable from the rule, so X' is in the case of
// X. Following X, c, X', c' and so on takes only left calls of the strict analysis and must come
// back to a rule it passed. That closes a strict cycle through some c, which the strict analysis
// does not prove succeeds. A single #recover can be proven by the strict analysis alone, but such
// a #recover always reaches one that neither analysis proves, so the bit of the rule is the same.
var sharingMutants = map[int][]recoveryCase{
	state.ShareDependent: {
		{"dependent", `rule s = r "x" / r "y" / r "z"
rule r = a #recover(skip=[a-z])
rule a = "a"`, "s", []string{"bz", "bw"}},
	},
	state.ShareContextKept: {
		{"context", `rule s = e ";" "!" #recover(skip=[^;]* ";") / e ";" "?"
rule e = t "+" n / n
rule t = e
rule n = [0-9]`, "s", []string{"1+2+3;", "1+2;x"}},
		// The growth of e at the start calls t with each seed of e, and the dependency memo keeps
		// the results of those calls, after the first, which defers, in their contexts: t with the
		// seed 1 matches 1. The recovery pass calls t at the start outside the growth, where only
		// its final result, 1+2, answers: the second alternative fails at ";", the third at !t, and
		// the parse fails. A kept result handed for every context answers it with 1, a failure
		// with a failure, and the second or the third alternative then matches.
		{"context call", `rule s = e ";" "!" #recover(skip=[^;]* ";") / t "+" n ";" "x" / !t n "+" n ";" "x"
rule e = t "+" n / n
rule t = e
rule n = d
rule d = [0-9]`, "s", []string{"1+2;x"}},
	},
}

// TestRecoverySharingMutants checks that each broken hand-off changes an outcome.
func TestRecoverySharingMutants(t *testing.T) {
	t.Parallel()
	for mut, cases := range sharingMutants {
		caught := false
		for _, c := range cases {
			if diffs, _, _ := sharingDiffs(t, c, mut); len(diffs) > 0 {
				caught = true
				t.Logf("mutant %d: %s", mut, diffs[0])
			}
		}
		if !caught {
			t.Errorf("mutant %d not caught", mut)
		}
	}
}
