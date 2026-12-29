//go:build !sxir_budget_controls_reference

package document_test

import (
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// orderUnits parses the Document of the case c, and again after each edit, and returns the units of each
// parse. Each has the result of a parse of its text from scratch, whose units it returns too.
func orderUnits(t *testing.T, prog *Program, c codegentest.DocumentOrderCase, backend Backend) (doc, fresh []uint64) {
	t.Helper()
	d, err := prog.NewDocumentWith("main", c.Initial, ParseOptions{Backend: backend})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		var u, f uint64
		o := d.ParseDefaults()
		o.ComputeReport = &u
		got := resultJSON(d.ParseWith(o))
		want := resultJSON(prog.ParseWith("main", d.Text(), ParseOptions{Backend: backend, ComputeReport: &f}))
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
				doc, fresh := orderUnits(t, prog, c, backend)
				for i := range doc {
					if doc[i] > fresh[i] {
						t.Errorf("%v, parse %d: the Document counted %d units, a parse from scratch %d", backend, i, doc[i], fresh[i])
					}
				}
			}
		})
	}
}
