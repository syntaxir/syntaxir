//go:build !sxir_budget_controls_reference

package document_test

import (
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// A walk of a Document parse looks up the slot of each position that it reaches, before it has matched
// the minimum number of iterations too, and the iterations of the record it takes there decide whether
// it reaches the minimum ("Run Sites" in spec/runtime/parsing.md). An ordinary parse looks slots up
// from the minimum on. The tests below hold both on the engine's backends.

// belowMinimumRounds parses the Document of c with the record mutant mut on b, first and after each
// round of edits, and calls each with the units and the result of the parse and of a parse of its text
// from scratch without the mutant.
func belowMinimumRounds(t *testing.T, c codegentest.BelowMinimumCase, b Backend, mut int, each func(round int, units, fresh uint64, got, want string)) {
	t.Helper()
	belowMinimumParses(t, c, b, state.Tuning{SkipMut: mut}, func() {}, each)
}

// belowMinimumParses is belowMinimumRounds for a Document with the tuning tune, and calls before ahead of
// each of its parses.
func belowMinimumParses(t *testing.T, c codegentest.BelowMinimumCase, b Backend, tune state.Tuning, before func(), each func(round int, units, fresh uint64, got, want string)) {
	t.Helper()
	prog := mustCompile(t, c.Grammar)
	d, err := prog.NewDocumentWith("main", c.Text, ParseOptions{Backend: b, Tune: tune})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= len(c.Rounds); i++ {
		if i > 0 {
			for _, e := range c.Rounds[i-1] {
				if err := d.Edit(e.Start, e.End, e.Text); err != nil {
					t.Fatal(err)
				}
			}
		}
		fresh, want := freshUnits(t, prog, b, d.Text(), state.Tuning{})
		before()
		units, got, _ := documentUnits(d, d.ParseDefaults())
		each(i, units, fresh, got, want)
	}
}

// TestDocumentTakesRecordsBelowTheMinimum holds the parses of Documents whose walks reach records
// before their minimum to the result of a parse from scratch, its farthest failure and expected items
// included, and to at most its units. The last parse of codegentest.BelowMinimumLag counts more where
// the walks evaluate the iterations up to their minimum again. A mutant whose records count more
// iterations than they hold changes the result of the cases with a record too short for the minimum, and
// one whose records leave out a last iteration that matched the empty string that of the cases where only
// that iteration reaches it.
func TestDocumentTakesRecordsBelowTheMinimum(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	cases := append(codegentest.BelowMinimumCases(), codegentest.BelowMinimumEvery(5), codegentest.BelowMinimumEvery(40),
		codegentest.BelowMinimumLag(1, 50), codegentest.BelowMinimumLag(2, 50))
	for _, c := range cases {
		for _, b := range siteRecordBackends {
			t.Run(c.Name+"/"+b.String(), func(t *testing.T) {
				var stats state.HotStats
				belowMinimumParses(t, c, b, state.Tuning{Stats: &stats}, func() {}, func(round int, units, fresh uint64, got, want string) {
					if got != want {
						t.Errorf("round %d: the Document gives %s; a parse from scratch %s", round, got, want)
					}
					if units > fresh {
						t.Errorf("round %d: the Document counts %d units, more than the %d of a parse from scratch", round, units, fresh)
					}
				})
				if !c.Both && stats.WalkHits.Load() == 0 {
					t.Error("no walk takes a record, so the case does not reach the records")
				}
				for _, m := range []struct {
					name string
					mut  int
					want bool
				}{
					{"count more iterations than they hold", state.SkipNoMinimum, c.Short},
					{"leave out an empty last iteration", state.SkipNoEmptyLast, c.Empty},
				} {
					if !m.want {
						continue
					}
					var differs bool
					belowMinimumRounds(t, c, b, m.mut, func(_ int, _, _ uint64, got, want string) { differs = differs || got != want })
					if !differs {
						t.Errorf("the mutant whose records %s gives the result of a parse from scratch in every round", m.name)
					}
				}
			})
		}
	}
}

// TestOrdinaryParseTakesNoRecordBelowTheMinimum holds a parse of a text, whose walks reach records before
// their minimum in the slots of a hot site, to the same units and result with records that count more
// iterations than they hold: were the walk to take one before its minimum, as a Document's does, it would
// succeed where the element does not match often enough. The same records change the result of a Document
// of the text.
func TestOrdinaryParseTakesNoRecordBelowTheMinimum(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	c := codegentest.BelowMinimumEvery(40)
	prog := mustCompile(t, c.Grammar)
	for _, b := range siteRecordBackends {
		t.Run(b.String(), func(t *testing.T) {
			var stats state.HotStats
			units, want := freshUnits(t, prog, b, c.Text, state.Tuning{Stats: &stats})
			if stats.WalkHits.Load() == 0 {
				t.Fatal("no walk takes a record, so the parse does not reach the records of a hot site")
			}
			mutUnits, got := freshUnits(t, prog, b, c.Text, state.Tuning{SkipMut: state.SkipNoMinimum})
			if got != want || mutUnits != units {
				t.Errorf("records that count too many iterations give %d units and %s; want %d and %s", mutUnits, got, units, want)
			}
		})
	}
}

// evaluationsShape walks S with values for V and without them for N, from every position of a text of
// groups "bba;", whose inner site I has a minimum too.
const evaluationsShape = `@start
rule main = (V "!" / N "?" / W)* !.
rule V = x:S => x
rule N = S => 1
rule W = [ab;]
rule S = (E ";"?)#repeat(2,)
rule E = (I "a")+
rule I = ("b" X)#repeat(1,)
rule X = ""`

// TestDocumentEvaluatesASlotOnceForEachKindOfWalk holds each parse of a Document to at most one
// evaluation of the element of a site at a slot by walks without values and one by walks with values,
// besides the iteration that ends a walk: the step of the bound of a parse of a Document by the parse
// from scratch that rests on lookups before the minimum. In the cases where a walk with values reaches a
// record without them, both kinds evaluate a slot. A mutant whose walks turn to recording late, as those
// of an ordinary parse, evaluates a slot again.
func TestDocumentEvaluatesASlotOnceForEachKindOfWalk(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	shape := codegentest.BelowMinimumCase{Name: "nested", Grammar: evaluationsShape, Text: strings.Repeat("bba;", 6) + "?" + strings.Repeat("ba;", 4) + "!",
		Rounds: [][]codegentest.DocumentEdit{{{Start: 10, End: 11}}, {{Start: 23, End: 24, Text: "!"}}}}
	cases := append(codegentest.BelowMinimumCases(), codegentest.BelowMinimumEvery(5), codegentest.BelowMinimumEvery(40),
		codegentest.BelowMinimumLag(1, 50), codegentest.BelowMinimumLag(2, 50), shape)
	for _, c := range cases {
		for _, b := range siteRecordBackends {
			t.Run(c.Name+"/"+b.String(), func(t *testing.T) {
				visits := map[state.SkipVisitKey]int{}
				belowMinimumParses(t, c, b, state.Tuning{Visits: visits}, func() { clear(visits) }, func(round int, _, _ uint64, got, want string) {
					if got != want {
						t.Errorf("round %d: the Document gives %s; a parse from scratch %s", round, got, want)
					}
					if round == 0 && len(visits) == 0 {
						t.Error("the first parse evaluates no iteration of a site that it records")
					}
					both := false
					for k, n := range visits {
						if n > 1 {
							t.Errorf("round %d: %d evaluations at the slot %+v, want at most 1", round, n, k)
						}
						k.Build = !k.Build
						both = both || visits[k] > 0
					}
					if round == 0 && c.Both && !both {
						t.Error("no walk with values evaluates a slot that a walk without values recorded")
					}
				})
			})
		}
	}
	for _, b := range siteRecordBackends {
		t.Run("mutant/"+b.String(), func(t *testing.T) {
			visits, most := map[state.SkipVisitKey]int{}, 0
			belowMinimumParses(t, shape, b, state.Tuning{Visits: visits, SkipMut: state.SkipDocLate}, func() { clear(visits) },
				func(int, uint64, uint64, string, string) {
					for _, n := range visits {
						most = max(most, n)
					}
				})
			if most < 2 {
				t.Errorf("walks that look up late evaluate each slot at most %d times; the count does not see them", most)
			}
		})
	}
}
