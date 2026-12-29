//go:build !sxir_budget_controls_reference

package document_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/document"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// siteRecordRunsDiff compares the runs that the last parse of d recorded with those of ref, a Document of
// the same text that takes no site record (state.SkipNeverRecord) and so evaluates every element that d
// takes from a record: d must record the same runs, with the same elements, each of which examined at
// least the input of the reference's element. An element taken from a record holds the range of the rest
// of the walk that made the record, which covers its own. It returns the first difference, or "".
func siteRecordRunsDiff(d, ref *document.Document) string {
	got, want := d.Runs(), ref.Runs()
	keys := func(m map[state.RunKey]*state.RunRecord) []string {
		var out []string
		for k := range m {
			out = append(out, fmt.Sprintf("%v", k))
		}
		slices.Sort(out)
		return out
	}
	if g, w := keys(got), keys(want); !slices.Equal(g, w) {
		return fmt.Sprintf("recorded runs %v; the Document without site records recorded %v", g, w)
	}
	for _, k := range slices.SortedFunc(maps.Keys(want), func(a, b state.RunKey) int {
		return strings.Compare(fmt.Sprintf("%v", a), fmt.Sprintf("%v", b))
	}) {
		g, w := got[k].Elems, want[k].Elems
		if g.Len() != w.Len() {
			return fmt.Sprintf("run %v has %d elements; the Document without site records has %d", k, g.Len(), w.Len())
		}
		for i := range w.Len() {
			ge, we := g.Range(i, 1), w.Range(i, 1)
			if ge.Start != we.Start {
				return fmt.Sprintf("element %d of run %v starts at %d; the Document without site records at %d", i, k, ge.Start, we.Start)
			}
			if ge.From > we.From || ge.Examined < we.Examined {
				return fmt.Sprintf("element %d of run %v examined [%d, %d), not all of the [%d, %d) of the Document without site records", i, k, ge.From, ge.Examined, we.From, we.Examined)
			}
		}
	}
	return ""
}

// TestDocumentSiteRecordsAfterEdits parses the Documents of codegentest.SiteRecordCases after each of
// their edits, which change the length of the text across recorded segments: each parse gives the
// result of a parse of its text from scratch and counts at most its units, and records the runs of a
// Document that takes no site record (siteRecordRunsDiff). The parses make the takes that the case
// names (codegentest.SiteRecordTakes).
func TestDocumentSiteRecordsAfterEdits(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	for _, c := range codegentest.SiteRecordCases {
		if err := c.CheckEdits(); err != nil {
			t.Fatalf("case data: %v", err)
		}
		prog := mustCompile(t, c.Grammar)
		for _, b := range siteRecordBackends {
			t.Run(c.Name+"/"+b.String(), func(t *testing.T) {
				var stats state.HotStats
				d, err := prog.NewDocumentWith("main", c.Text, ParseOptions{Backend: b, Tune: state.Tuning{Stats: &stats}})
				if err != nil {
					t.Fatal(err)
				}
				ref, err := prog.NewDocumentWith("main", c.Text, ParseOptions{Backend: b, Tune: state.Tuning{SkipMut: state.SkipNeverRecord}})
				if err != nil {
					t.Fatal(err)
				}
				for i := 0; i <= len(c.Edits); i++ {
					step := "first parse"
					if i > 0 {
						e := c.Edits[i-1]
						step = fmt.Sprintf("parse after edit %d %v", i, e)
						if err := d.Edit(e.Start, e.End, e.Text); err != nil {
							t.Fatalf("%s: %v", step, err)
						}
						if err := ref.Edit(e.Start, e.End, e.Text); err != nil {
							t.Fatal(err)
						}
					}
					fresh, want := freshUnits(t, prog, b, d.Text(), state.Tuning{})
					u, got, _ := documentUnits(d, d.ParseDefaults())
					if got != want {
						t.Fatalf("%s: the Document gives %s; a parse from scratch %s", step, got, want)
					}
					if u > fresh {
						t.Errorf("%s: the Document counts %d units, more than the %d of a parse from scratch", step, u, fresh)
					}
					// The reference's outcome is that of the parse from scratch too; its runs are what it is for.
					_, _ = ref.ParseWith(ref.ParseDefaults())
					if diff := siteRecordRunsDiff(d, ref); diff != "" {
						t.Fatalf("%s: %s", step, diff)
					}
				}
				if m := c.Takes.Missing(stats.WalkHits.Load(), stats.RunTakes.Load(), stats.ScanTakes.Load()); m != "" {
					t.Errorf("the parses made no %s take from a site record", m)
				}
				// A site whose iterations have values for some walks and none for others is one of a merged rule,
				// whose walks all have values in a Document parse.
				if n := stats.ValueFreeHits.Load(); n != 0 {
					t.Errorf("%d walks without values took records of walks with values", n)
				}
			})
		}
	}
}
