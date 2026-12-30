//go:build !sxir_budget_controls_reference

package engine_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

// Cases of what a recovery pass takes from the strict memo (adoptionCase) where the call protocols of
// the backends differ most: calls of adoptable rules that a skip by the next character ends at, and
// deferred calls in a grammar with a left-recursion cycle.
var (
	// Each statement begins with alternatives whose first call is of an adoptable rule. Where the next
	// character begins neither keyword, a parser may skip the characters of the rule but not the
	// call, which the first-call record counts and which takes a strict result.
	skippedCase = adoptionCase{"skipped alternatives", `rule prog = item* $$
rule item = stmt #recover(skip=[^;]* ";")
rule stmt = kif w ";" / kif "(" ")" ";" / kfor w ";" / kfor "(" ")" ";" / w "=" ";"
rule kif = "if" !idc
rule kfor = "for" !idc
rule idc = [a-z]
rule w = " "? idc+`, "x=;if a;for();%;z=;if();x;x=;", -1}
	// cycleCase with an action that makes the calls of k value-free: a call that builds no value takes
	// a strict result where it is deferred too, whatever the grammar's left recursion, so the pass
	// takes as many results as that of deferredCase.
	valueFreeCycleCase = adoptionCase{"deferred, left recursion, no value", `rule main = item* $$
rule item = (k "." / k ";") #recover(skip=[^;]* ";") => 1
rule k = l [0-9]
rule l = [a-z]
rule e = e "+" k / k`, "a1;b2;c3;1;", 5}
)

// TestRecoveryAdoptionCalls checks the cases above as TestRecoveryAdoptionExact does those of
// adoptionCases, and that the pass takes strict results in the statements of skippedCase.
func TestRecoveryAdoptionCalls(t *testing.T) {
	t.Parallel()
	for _, c := range []adoptionCase{skippedCase, valueFreeCycleCase} {
		for _, d := range adoptionDiffs(t, c, 0) {
			t.Error(d)
		}
	}
	compiled, err := compileTestSource(skippedCase.grammar, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range sharingBackends {
		if r := runAdoption(compiled.OnBackend(b), passEntries[0], skippedCase.input, state.Tuning{ShareMeasure: true}); r.stats.Taken == 0 {
			t.Errorf("%v: the recovery pass takes no strict result", b)
		}
	}
}

// TestRecoveryAdoptionRecognition checks that a recognition, in which no rule of the case builds a
// value, answers the deferred call that a parse with values evaluates in a grammar with a
// left-recursion cycle.
func TestRecoveryAdoptionRecognition(t *testing.T) {
	t.Parallel()
	compiled, err := compileTestSource(cycleCase.grammar, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range sharingBackends {
		for _, e := range passEntries {
			want := cycleCase.taken
			switch e.name {
			case "recognize":
				want = deferredCase.taken
			case "prefix":
				continue // it has a pass of its own over the input (TestRecoveryAdoptionExact)
			}
			if r := runAdoption(compiled.OnBackend(b), e, cycleCase.input, state.Tuning{ShareMeasure: true}); r.stats.Taken != want {
				t.Errorf("%v, %s: the strict memo replaces %d evaluations, want %d", b, e.name, r.stats.Taken, want)
			}
		}
	}
}

// TestRecoveryAdoptionAgrees checks that every backend, and a program loaded from a compiled grammar,
// takes the strict results that the closure backend takes: the parse returns the same and counts the
// same units on every case and entry point, under the settings of Tuning.ShareMut that take other
// results too, so that no backend decides by a rule of its own.
func TestRecoveryAdoptionAgrees(t *testing.T) {
	t.Parallel()
	for _, c := range append([]adoptionCase{skippedCase, valueFreeCycleCase}, adoptionCases...) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			compiled, err := compileTestSource(c.grammar, "")
			if err != nil {
				t.Fatal(err)
			}
			ref := compiled.OnBackend(engine.Closure)
			for _, v := range passVariants {
				ps := v.parsers(t, compiled)
				for _, e := range passEntries {
					for _, mut := range []int{0, state.ShareOff, state.ShareEveryRule, state.ShareDeferredAlways, state.ShareOverSilent} {
						tune := state.Tuning{ShareMut: mut}
						want, got := runAdoption(ref, e, c.input, tune), runAdoption(ps[e.name], e, c.input, tune)
						if got.out != want.out {
							t.Errorf("%s, %s, setting %d: got %v, on the closure backend %v", v.name, e.name, mut, got.out, want.out)
						}
					}
				}
			}
		})
	}
}
