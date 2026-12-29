//go:build !sxir_budget_controls_reference

package document_test

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// orderUnits parses the Document of the case c, and again after each edit, and returns the units of each
// parse. Each has the result of a parse of its text from scratch, whose units it returns too. The
// parses have the test-only settings tune.
func orderUnits(t *testing.T, prog *Program, c codegentest.DocumentOrderCase, backend Backend, tune state.Tuning) (doc, fresh []uint64) {
	t.Helper()
	d, err := prog.NewDocumentWith("main", c.Initial, ParseOptions{Backend: backend, Tune: tune})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		var u, f uint64
		o := d.ParseDefaults()
		o.ComputeReport = &u
		got := resultJSON(d.ParseWith(o))
		want := resultJSON(prog.ParseWith("main", d.Text(), ParseOptions{Backend: backend, ComputeReport: &f, Tune: tune}))
		if got != want {
			t.Fatalf("%s, %v, parse %d: Document %s; from scratch %s", c.Name, backend, i, got, want)
		}
		doc, fresh = append(doc, u), append(fresh, f)
		if i == len(c.Edits) {
			return doc, fresh
		}
		if err := d.Edit(c.Edits[i].Start, c.Edits[i].End, c.Edits[i].Text); err != nil {
			t.Fatal(err)
		}
	}
}

// TestDocumentUnitsDoNotDependOnCallOrder checks that no parse of a Document of
// codegentest.DocumentOrderCases counts more compute units than a parse from scratch, on every backend.
func TestDocumentUnitsDoNotDependOnCallOrder(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.DocumentOrderCases() {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			prog := mustCompile(t, c.Src)
			for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
				doc, fresh := orderUnits(t, prog, c, backend, state.Tuning{})
				for i := range doc {
					if doc[i] > fresh[i] {
						t.Errorf("%v, parse %d: the Document counted %d units, a parse from scratch %d", backend, i, doc[i], fresh[i])
					}
				}
			}
		})
	}
}

// TestDocumentUnitsDoNotDependOnCallOrderControl checks that TestDocumentUnitsDoNotDependOnCallOrder
// needs the results of a context to belong to a sequence of growths: where they belong to the set of
// the growths, a Document of the case of two leaders in either order counts more than a parse from
// scratch.
func TestDocumentUnitsDoNotDependOnCallOrderControl(t *testing.T) {
	t.Parallel()
	const name = "two leaders in either order"
	cases := codegentest.DocumentOrderCases()
	i := slices.IndexFunc(cases, func(c codegentest.DocumentOrderCase) bool { return c.Name == name })
	if i < 0 {
		t.Fatalf("no case %q", name)
	}
	prog := mustCompile(t, cases[i].Src)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		doc, fresh := orderUnits(t, prog, cases[i], backend, state.Tuning{MemoMut: state.CtxNestSet})
		more := false
		for k := range doc {
			more = more || doc[k] > fresh[k]
		}
		if !more {
			t.Errorf("%v: no parse counted more than from scratch with results kept by the set of growths", backend)
		}
	}
}

// TestDocumentUnitsRandomCycles checks the same on random cycles (codegentest.RandomDocumentOrderCase).
func TestDocumentUnitsRandomCycles(t *testing.T) {
	t.Parallel()
	seeds := uint64(300)
	if codegentest.Long() {
		seeds = 10000
	}
	grammars := 0
	for seed := range seeds {
		c := codegentest.RandomDocumentOrderCase(seed)
		g, err := enginetest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v\n%s", c.Name, err, c.Src)
		}
		prog, err := entry.Compile(g, entry.Options{})
		if err != nil {
			continue // a rule that has no result at any position, or one that nothing calls
		}
		grammars++
		doc, fresh := orderUnits(t, prog, c, Closure, state.Tuning{})
		for i := range doc {
			if doc[i] > fresh[i] {
				t.Errorf("%s, parse %d: the Document counted %d units, a parse from scratch %d\n%s", c.Name, i, doc[i], fresh[i], c.Src)
				break
			}
		}
	}
	if grammars < int(seeds)/2 {
		t.Errorf("only %d of %d grammars compile", grammars, seeds)
	}
}
