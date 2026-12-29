//go:build !sxir_budget_controls_reference

package document_test

import (
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestDocumentShortWalks holds the parse after the edit of each of codegentest.ShortWalkCases to at most
// the units of a parse from scratch, with the same result, and to the bound of the case, which it passes
// when a repetition that resumed iterations and fell short of its minimum leaves no record of its start.
func TestDocumentShortWalks(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	for _, c := range codegentest.ShortWalkCases() {
		prog := mustCompile(t, c.Grammar)
		for _, b := range siteRecordBackends {
			t.Run(c.Name+"/"+b.String(), func(t *testing.T) {
				d, err := prog.NewDocumentWith("main", c.Text, ParseOptions{Backend: b})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.Parse(); err != nil {
					t.Fatal(err)
				}
				if err := d.Edit(c.Edit.Start, c.Edit.End, c.Edit.Text); err != nil {
					t.Fatal(err)
				}
				fresh, want := freshUnits(t, prog, b, d.Text(), state.Tuning{})
				u, got, _ := documentUnits(d, d.ParseDefaults())
				if got != want {
					t.Fatalf("the Document gives %s; a parse from scratch %s", got, want)
				}
				if u > fresh || u > c.MaxUnits {
					t.Errorf("the Document counts %d units; want at most %d, and the %d of a parse from scratch", u, c.MaxUnits, fresh)
				}
			})
		}
	}
}
