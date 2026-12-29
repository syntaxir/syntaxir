package engine

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// firstUnits parses text with prog once from scratch and once as the first parse of a new Document, on
// back, and returns the compute units of each, failing the test unless both give the same result.
func firstUnits(t *testing.T, prog *Program, text string, back Backend) (fresh, doc uint64) {
	t.Helper()
	o := ParseOptions{Backend: back, Unit: input.Bytes}
	of := o
	of.ComputeReport = &fresh
	want, werr := prog.ParseWith("main", text, of)
	d, err := prog.NewDocumentWith("main", text, o)
	if err != nil {
		t.Fatal(err)
	}
	od := o
	od.ComputeReport = &doc
	got, gerr := d.ParseWith(od)
	if g, w := dump(t, got, gerr), dump(t, want, werr); g != w {
		t.Fatalf("%v: the Document parses\n%s\nwhere the parse from scratch gives\n%s", back, g, w)
	}
	return fresh, doc
}

// TestDocumentFirstParseTakesRecoveredErrorsFree checks that the first parse of a Document counts at
// most the units of the parse from scratch where a memoized rule recovers errors
// (spec/runtime/documents.md, Bound, item 1). The parse from scratch defers the memoization of item
// to its second call at a position, so it neither stores nor takes the error that item recovers;
// the Document stores every first call, and its store must take the error at no unit
// (codegentest.FirstParseUnitsCases). The generated Go and TypeScript Documents count as the engine's
// on the same cases.
func TestDocumentFirstParseTakesRecoveredErrorsFree(t *testing.T) {
	for _, c := range codegentest.FirstParseUnitsCases {
		prog := mustCompile(t, c.Grammar)
		for _, back := range []Backend{Closure, Bytecode, BytecodeIterative} {
			t.Run(fmt.Sprintf("%s/%v", c.Name, back), func(t *testing.T) {
				fresh, doc := firstUnits(t, prog, c.Text, back)
				t.Logf("units: from scratch %d, first parse of the Document %d", fresh, doc)
				if doc > fresh {
					t.Errorf("the first parse of the Document counts %d units, the parse from scratch %d", doc, fresh)
				}
			})
		}
	}
}

// TestDocumentFirstParseCountsTakesAtMostTheRest checks that the first parse of a Document counts
// at most the units of the parse from scratch where the walks of a run site take records that the parse
// from scratch has not made (codegentest.WalkUnitsCases): a walk that takes a record counts its key, and
// at least one unit, but at most the record's bound on what a walk that evaluates the rest counts: one
// unit for each iteration, and where the walk would take the record of a later position, at most what
// that take counts.
func TestDocumentFirstParseCountsTakesAtMostTheRest(t *testing.T) {
	for _, c := range codegentest.WalkUnitsCases {
		prog := mustCompile(t, c.Grammar)
		for _, back := range []Backend{Closure, Bytecode, BytecodeIterative} {
			t.Run(fmt.Sprintf("%s/%v", c.Name, back), func(t *testing.T) {
				fresh, doc := firstUnits(t, prog, c.Text, back)
				t.Logf("units: from scratch %d, first parse of the Document %d", fresh, doc)
				if doc > fresh {
					t.Errorf("the first parse of the Document counts %d units, the parse from scratch %d", doc, fresh)
				}
			})
		}
	}
}

// takeUnits returns the units of a parse of c.Text from scratch, or of a stream parse of it, and the
// number of walks that took a record.
func takeUnits(t *testing.T, prog *Program, c codegentest.TakeUnitsCase, back Backend, stream bool) (units uint64, takes int64) {
	t.Helper()
	var stats state.HotStats
	o := ParseOptions{Backend: back, Unit: input.Bytes, ComputeReport: &units, Tune: state.Tuning{Stats: &stats}}
	var err error
	if stream {
		err = prog.ParseStreamWith("main", strings.NewReader(c.Text), func(value.Node) error { return nil }, o)
	} else {
		_, err = prog.ParseWith("main", c.Text, o)
	}
	if err != nil {
		t.Fatal(err)
	}
	return units, stats.WalkHits.Load()
}

// TestTakesCountInEveryParse checks that a walk that takes a record counts in a parse from scratch and in
// a stream as it does in a Document, alike on every backend (codegentest.TakeUnitsCases), and holds the
// total of the grammar of nested takes, whose takes are nearly all of its units, to one unit for each: with
// none, the total is 5950.
func TestTakesCountInEveryParse(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	for _, c := range codegentest.TakeUnitsCases {
		prog := mustCompile(t, c.Grammar)
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%v", c.Name, stream), func(t *testing.T) {
				want, takes := takeUnits(t, prog, c, Closure, stream)
				t.Logf("%d units, %d takes", want, takes)
				if takes == 0 {
					t.Error("no walk takes a record")
				}
				for _, back := range []Backend{Bytecode, BytecodeIterative} {
					if got, _ := takeUnits(t, prog, c, back, stream); got != want {
						t.Errorf("%v counts %d units, the closure backend %d", back, got, want)
					}
				}
			})
		}
	}
	nested := codegentest.TakeUnitsCase{Grammar: "@start\nrule main = (-r \"!\" / .)* $$\nrule r = ((\"ab\")* (\"cd\")*)#repeat(0,1000000000)",
		Text: strings.Repeat("ab", 40) + strings.Repeat("cd", 40) + strings.Repeat("abcd", 250)}
	if got, takes := takeUnits(t, mustCompile(t, nested.Grammar), nested, Closure, false); got != 169812 {
		t.Errorf("the nested takes count %d units with %d takes, want 169812", got, takes)
	}
}

// TestResumingARunCountsNothing checks the units of Documents whose walks resume a recorded run and then
// take a record, and take a record that holds a resumed run (codegentest.ResumeTakeCases): alike for 40 and
// for 80 iterations after the edit, as resuming a run is no take, the pinned ones on every backend, and at
// most those of a parse of the text from scratch.
func TestResumingARunCountsNothing(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	for _, n := range []int{40, 80} {
		for _, c := range codegentest.ResumeTakeCases(n) {
			prog := mustCompile(t, c.Grammar)
			for _, back := range []Backend{Closure, Bytecode, BytecodeIterative} {
				t.Run(fmt.Sprintf("%s/%d/%v", c.Name, n, back), func(t *testing.T) {
					o := ParseOptions{Backend: back, Unit: input.Bytes}
					d, err := prog.NewDocumentWith("main", c.Text, o)
					if err != nil {
						t.Fatal(err)
					}
					text := c.Text
					for i := 0; i <= len(c.Edits); i++ {
						if i > 0 {
							e := c.Edits[i-1]
							if err := d.Edit(e.Start, e.End, e.Text); err != nil {
								t.Fatal(err)
							}
							text = text[:e.Start] + e.Text + text[e.End:]
						}
						var stats state.HotStats
						var got, fresh uint64
						od, of := o, o
						od.ComputeReport, of.ComputeReport = &got, &fresh
						od.Tune.Stats = &stats
						if _, err := d.ParseWith(od); err != nil {
							t.Fatal(err)
						}
						if _, err := prog.ParseWith("main", text, of); err != nil {
							t.Fatal(err)
						}
						if took, want := stats.WalkHits.Load() > 0, !slices.Contains(c.NoTake, i); took != want {
							t.Errorf("parse %d: a walk takes a record: %v, want %v", i, took, want)
						}
						if got > fresh {
							t.Errorf("parse %d: %d units, more than the %d of a parse from scratch", i, got, fresh)
						}
						if i > 0 && (i > len(c.Units) || got != c.Units[i-1]) {
							t.Errorf("parse %d: %d units, %d from scratch, want %v", i, got, fresh, c.Units)
						}
					}
				})
			}
		}
	}
}
