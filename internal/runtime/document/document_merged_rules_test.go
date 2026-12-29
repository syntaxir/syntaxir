//go:build !sxir_budget_controls_reference

package document_test

import (
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestDocumentMergedRules holds the parses of codegentest.MergedRuleCases, the first and those after each
// round of edits, to at most the units of a parse of the text from scratch, with the same result, and the
// first to the bound of the case.
func TestDocumentMergedRules(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	for _, c := range codegentest.MergedRuleCases() {
		prog := mustCompile(t, c.Grammar)
		for _, b := range siteRecordBackends {
			t.Run(c.Name+"/"+b.String(), func(t *testing.T) {
				d, err := prog.NewDocumentWith("main", c.Text, ParseOptions{Backend: b})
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
					u, got, _ := documentUnits(d, d.ParseDefaults())
					if got != want {
						t.Fatalf("round %d: the Document gives %s; a parse from scratch %s", i, got, want)
					}
					if u > fresh {
						t.Errorf("round %d: the Document counts %d units, more than the %d of a parse from scratch", i, u, fresh)
					}
					if i == 0 && c.FirstUnits != 0 && u > c.FirstUnits {
						t.Errorf("the first parse counts %d units; want at most %d", u, c.FirstUnits)
					}
				}
			})
		}
	}
}
