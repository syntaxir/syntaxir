//go:build !sxir_budget_controls_reference

package document_test

import (
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime"
)

// A reused result can take a parse over any length of text at one call. When the parse then stores past the
// positions that earlier parses reached, its memo adds a chunk for each 2,048 of them, which its units do not
// count (spec/runtime/documents.md#bound-of-a-document-parse). The chunks must stay empty: the memory for a
// longer text grows by their descriptors only, not by a slot for each position.
func TestDocumentStoreBehindALongReusedResult(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = r "c" s $$
rule r = "a"* "b"
rule s = "d" / "e"`)
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		// parse returns the units and the bytes of new slot storage of the parse that reuses r over n positions.
		parse := func(n int) (units, added uint64) {
			d, err := prog.NewDocumentWith("main", strings.Repeat("a", n)+"bx", base)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); err == nil {
				t.Fatal("the text without c parses")
			}
			if err := d.Edit(n+1, n+2, "cd"); err != nil {
				t.Fatal(err)
			}
			before := d.Memo().SlotStorage()
			opts := base
			opts.ComputeReport = &units
			opts.Limits.Compute = runtime.Unlimited
			if _, err := d.ParseWith(opts); err != nil {
				t.Fatal(err)
			}
			if st := d.Stats(); st.MemoHits != 1 || st.ResumedElements != 0 {
				t.Fatalf("%d positions: %+v, want one memo hit and no resumed element", n, st)
			}
			return units, d.Memo().SlotStorage() - before
		}
		const chunk, few, many = 2048, 8, 64
		units, added := parse(few * chunk)
		unitsMany, addedMany := parse(many * chunk)
		if unitsMany != units {
			t.Errorf("%d units over %d positions, %d over %d", units, few*chunk, unitsMany, many*chunk)
		}
		if per := (addedMany - added) / (many - few); per == 0 || per > 128 {
			t.Errorf("%d bytes for each further chunk, want a descriptor of at most 128", per)
		}
	})
}
