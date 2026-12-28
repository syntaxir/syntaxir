//go:build !sxir_budget_controls_reference

package document_test

import (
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
	prog := mustCompile(t, c.Grammar)
	d, err := prog.NewDocumentWith("main", c.Text, ParseOptions{Backend: b, Tune: state.Tuning{SkipMut: mut}})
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
				belowMinimumRounds(t, c, b, 0, func(round int, units, fresh uint64, got, want string) {
					if got != want {
						t.Errorf("round %d: the Document gives %s; a parse from scratch %s", round, got, want)
					}
					if units > fresh {
						t.Errorf("round %d: the Document counts %d units, more than the %d of a parse from scratch", round, units, fresh)
					}
				})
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
