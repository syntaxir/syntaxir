//go:build !sxir_budget_controls_reference

package document_test

import (
	"fmt"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

// A walk of a run site in a Document parse that takes a record after iterations of its own shares the
// rest of the walk that the record holds, with no copy and no unit ("Run Sites" in
// spec/runtime/parsing.md): its list joins the record's values after its own, and a resumed run that
// takes the record joins the record's iterations after its elements. Each taken iteration keeps the
// input range that its own evaluation examined, so that a later parse reuses it together with the
// iterations after it wherever the rest of the walk from it examined only slots that the edit left
// alone. The tests below hold the witnesses of these rules on the engine's backends.

// sharedSuffixF25m makes the walks of R0 take the record of a walk of the same site after iterations of
// their own at every length: an iteration of (("a")?)+ that matches no input costs less than the copy of
// the suffix that the walk took.
const sharedSuffixF25m = `@start
rule main = R0 !.
rule R0 = R0 "a" (R2)? / !!R0 R2 / "a"
rule R1 = R1 / (("a")?)+
rule R2 = !R1`

// sharedSuffixTwoWalks walks the site of W at 1 and then at 0. A parse from scratch keeps no record of the
// first walk, since the site is not hot, and the second advances over each of the n letters again, at
// n units. The second walk of a Document evaluates one iteration and takes the record at 1: at 2 units, or
// at n + 1 with a unit for each of the n - 1 elements of the suffix.
const sharedSuffixTwoWalks = `@start
rule main = "a" W "b" / W !.
rule W = "z" W / (("a")?)+`

// TestDocumentSharedSuffixFirstParse holds the first parse of a Document of sharedSuffixF25m and
// sharedSuffixTwoWalks to at most the units of a parse from scratch, with the same result. The mutant whose
// takes count a unit for each element of the suffix, as a copy outside a Document does, counts more on
// the second grammar. On the first it does so only if the walks of a lookahead do not answer the calls outside it,
// since only the last walk then takes a record after iterations of its own.
func TestDocumentSharedSuffixFirstParse(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	for _, c := range []struct {
		name, grammar string
		control       bool
	}{{"nested lookaheads", sharedSuffixF25m, false}, {"two walks", sharedSuffixTwoWalks, true}} {
		t.Run(c.name, func(t *testing.T) { sharedSuffixFirstParse(t, c.grammar, c.control) })
	}
}

// sharedSuffixFirstParse is TestDocumentSharedSuffixFirstParse for one grammar, with the mutant's check at the
// largest length if control is set.
func sharedSuffixFirstParse(t *testing.T, grammar string, control bool) {
	prog := mustCompile(t, grammar)
	for _, b := range siteRecordBackends {
		for _, n := range []int{16, 32, 64} {
			t.Run(fmt.Sprintf("%v/%d", b, n), func(t *testing.T) {
				text := strings.Repeat("a", n)
				over := map[int]bool{}
				for _, mut := range []int{0, state.SkipDocCopy} {
					tune := state.Tuning{SkipMut: mut}
					fresh, want := freshUnits(t, prog, b, text, tune)
					d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: b, Tune: tune})
					if err != nil {
						t.Fatal(err)
					}
					u, got, _ := documentUnits(d, d.ParseDefaults())
					if got != want {
						t.Fatalf("mutant %d: first parse gives %s; from scratch %s", mut, got, want)
					}
					if mut == 0 && u > fresh {
						t.Errorf("first parse counts %d units, more than the %d of a parse from scratch", u, fresh)
					}
					over[mut] = u > fresh
				}
				if control && n == 64 && !over[state.SkipDocCopy] {
					t.Errorf("the mutant whose takes count the suffix counts no more than a parse from scratch")
				}
			})
		}
	}
}

// TestDocumentSharedSuffixLongWitness holds the reparse of the witness c1 of siteRecordWitnesses at a
// length where the copies of its descending walks counted more than a parse from scratch to at most the
// units of that parse, and the mutant whose takes count the suffix to more.
func TestDocumentSharedSuffixLongWitness(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	var grammar string
	for _, c := range siteRecordWitnesses {
		if c.name == "c1" {
			grammar = c.grammar
		}
	}
	prog := mustCompile(t, grammar)
	const k = 1600
	for _, b := range siteRecordBackends {
		t.Run(b.String(), func(t *testing.T) {
			over := map[int]bool{}
			for _, mut := range []int{0, state.SkipDocCopy} {
				tune := state.Tuning{SkipMut: mut}
				text, e := siteRecordWitnessText(k)
				d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: b, Tune: tune})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.Parse(); err != nil {
					t.Fatal(err)
				}
				if err := d.Edit(e.Start, e.End, e.Text); err != nil {
					t.Fatal(err)
				}
				fresh, want := freshUnits(t, prog, b, d.Text(), tune)
				u, got, _ := documentUnits(d, d.ParseDefaults())
				if got != want {
					t.Fatalf("mutant %d: reparse gives %s; from scratch %s", mut, got, want)
				}
				if mut == 0 && u > fresh {
					t.Errorf("reparse counts %d units, more than the %d of a parse from scratch", u, fresh)
				}
				over[mut] = u > fresh
			}
			if !over[state.SkipDocCopy] {
				t.Errorf("the mutant whose takes count the suffix counts no more than a parse from scratch")
			}
		})
	}
}

// sharedSuffixOwnRanges walks L from 2 in the first alternative, which fails, and from 0 in the second,
// whose walk takes the record of position 2 after its own first iteration: its run holds the iterations
// of the record, which a reparse resumes.
const sharedSuffixOwnRanges = `@start
rule main = "ab" L "x" / L "y"
rule L = ("ab")*`

// TestDocumentTakenIterationsKeepOwnRanges edits the last character of the text, after every iteration
// of L, and holds the reparse to the same units at every length: each iteration that the run of L from 0
// took from the record keeps the range its own evaluation examined, so the reparse reuses them all. The
// mutant whose taken iterations each hold the range of the whole rest of the walk from the record, as
// the record's own range does, reuses none of them, and its reparse grows with the length.
func TestDocumentTakenIterationsKeepOwnRanges(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	prog := mustCompile(t, sharedSuffixOwnRanges)
	for _, b := range siteRecordBackends {
		t.Run(b.String(), func(t *testing.T) {
			edited := map[int]map[int]uint64{0: {}, state.SkipDocWhole: {}}
			for _, mut := range []int{0, state.SkipDocWhole} {
				tune := state.Tuning{SkipMut: mut}
				for _, n := range []int{100, 200} {
					text := strings.Repeat("ab", n) + "y"
					d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: b, Tune: tune})
					if err != nil {
						t.Fatal(err)
					}
					if _, err := d.Parse(); err != nil {
						t.Fatal(err)
					}
					if err := d.Edit(2*n, 2*n+1, "y"); err != nil {
						t.Fatal(err)
					}
					fresh, want := freshUnits(t, prog, b, d.Text(), tune)
					u, got, _ := documentUnits(d, d.ParseDefaults())
					if got != want {
						t.Fatalf("mutant %d, n=%d: reparse gives %s; from scratch %s", mut, n, got, want)
					}
					if mut == 0 && u > fresh {
						t.Errorf("n=%d: reparse counts %d units, more than the %d of a parse from scratch", n, u, fresh)
					}
					edited[mut][n] = u
				}
			}
			if u := edited[0]; u[100] != u[200] {
				t.Errorf("reparse after an edit past the run depends on its length: %d units at n=100, %d at n=200", u[100], u[200])
			}
			if u := edited[state.SkipDocWhole]; u[200] <= u[100] {
				t.Errorf("the mutant whose taken iterations hold the range of the rest counts %d units at n=100 and %d at n=200", u[100], u[200])
			}
		})
	}
}
