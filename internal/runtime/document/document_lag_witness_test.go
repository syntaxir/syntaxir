//go:build !sxir_budget_controls_reference

package document_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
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

// TestDocumentUnitsAtMostFromScratchUnderEditChains parses after random chains of insertions,
// deletions and replacements, at 0 and at the end of the text too, on grammars with rules that match
// the empty string at the points of the edits, on every backend of the engine: each parse returns the
// result of a parse of its text from scratch and counts at most its units (spec/runtime/documents.md,
// Bound). The grammars have no recovery and no sites. An edit that lost an entry that examined
// nothing, or a join that kept two entries under one key or answered fewer calls than the two, counted
// more than the parse from scratch or broke the result.
func TestDocumentUnitsAtMostFromScratchUnderEditChains(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	t.Parallel()
	grammars := []string{
		codegentest.InsertionPointWitness(6).Grammar,
		"@start\nrule main = (o d sep)* $$\nrule o = sep sep => \"o\"\nrule sep = \"\"\nrule d = [0-9] / \"x\"",
	}
	for gi, src := range grammars {
		prog := mustCompile(t, src)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			t.Run(fmt.Sprintf("g%d/%s", gi, b), func(t *testing.T) {
				for seed := range uint64(20) {
					rng := rand.New(rand.NewPCG(seed, 1217))
					text := []byte(strings.Repeat("0x", 6))
					d, err := prog.NewDocumentWith("main", string(text), ParseOptions{Backend: b})
					if err != nil {
						t.Fatal(err)
					}
					for step := range 60 {
						for range 1 + rng.IntN(4) {
							at := rng.IntN(len(text) + 1)
							end, rep := at, ""
							switch rng.IntN(3) {
							case 0:
								rep = string("05x"[rng.IntN(3)])
							case 1:
								end = min(len(text), at+rng.IntN(3))
							default:
								end, rep = min(len(text), at+1), string("05x"[rng.IntN(3)])
							}
							if err := d.Edit(at, end, rep); err != nil {
								t.Fatal(err)
							}
							text = append(append(append([]byte{}, text[:at]...), rep...), text[end:]...)
						}
						var units, fresh uint64
						var got string
						o := d.ParseDefaults()
						o.Limits = runtime.Limits{Compute: 1 << 40}
						_, _ = d.ParseWithCapture(o, func(p *state.Parser, n value.Node, err error) error {
							units, got = p.Control.Used-p.Control.Doc, dump(t, n, err)
							return err
						})
						n, err := prog.ParseWith("main", d.Text(), ParseOptions{Backend: b, ComputeReport: &fresh, Limits: runtime.Limits{Compute: 1 << 40}})
						if want := dump(t, n, err); got != want {
							t.Fatalf("seed %d step %d %q: the parse returned\n%s\nwant the result from scratch\n%s", seed, step, d.Text(), got, want)
						}
						if units > fresh {
							t.Fatalf("seed %d step %d %q: the parse counted %d units, more than the %d of a parse from scratch", seed, step, d.Text(), units, fresh)
						}
					}
				}
			})
		}
	}
}
