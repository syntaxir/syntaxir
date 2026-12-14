//go:build !sxir_budget_controls_reference

package document_test

import (
	"fmt"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestDocumentLagWitnessesAtMostFromScratch runs the lag witnesses (codegentest.LagWitness), whose last
// parse meets memo entries a hundred and more edits behind the log, and the insertion point witnesses
// (codegentest.InsertionPointWitness), whose last parse meets entries that examined nothing at the
// points of insertions, on every backend of the engine: the last parse returns the result of a parse
// of its text from scratch and counts at most its units (spec/runtime/documents.md, Bound). A lookup
// that treated the entries far behind as absent, or an insertion that kept an entry that examined
// nothing only before the inserted input, counted more than the parse from scratch. The shared sessions compare
// the transcripts of the witnesses across the engine and the generated libraries.
func TestDocumentLagWitnessesAtMostFromScratch(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	t.Parallel()
	for _, w := range []codegentest.DocumentSession{
		codegentest.LagWitness("lag carried", codegentest.LagCarriedGrammar),
		codegentest.LagWitness("lag predicate", codegentest.LagPredicateGrammar),
		codegentest.InsertionPointWitness(3),
		codegentest.InsertionPointWitness(8),
	} {
		prog := mustCompile(t, w.Grammar)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			t.Run(fmt.Sprintf("%s/%s", w.Name, b), func(t *testing.T) {
				d, err := prog.NewDocumentWith("main", w.Text, ParseOptions{Backend: b})
				if err != nil {
					t.Fatal(err)
				}
				var units uint64
				var got string
				for _, s := range w.Steps {
					if !s.Parse {
						for range max(s.Times, 1) {
							if err := d.Edit(s.Start, s.End, s.Text); err != nil {
								t.Fatal(err)
							}
						}
						continue
					}
					o := d.ParseDefaults()
					o.Limits = runtime.Limits{Compute: 1 << 40}
					_, err := d.ParseWithCapture(o, func(p *state.Parser, n value.Node, err error) error {
						units = p.Control.Used - p.Control.Doc
						got = dump(t, n, err)
						return err
					})
					if err != nil {
						t.Fatal(err)
					}
				}
				var fresh uint64
				n, err := prog.ParseWith("main", d.Text(), ParseOptions{Backend: b, ComputeReport: &fresh, Limits: runtime.Limits{Compute: 1 << 40}})
				if want := dump(t, n, err); got != want {
					t.Fatalf("the last parse returned\n%s\nwant the result from scratch\n%s", got, want)
				}
				if units > fresh {
					t.Fatalf("the last parse counted %d units, more than the %d of a parse from scratch", units, fresh)
				}
				t.Logf("%d units, %d from scratch", units, fresh)
			})
		}
	}
}
