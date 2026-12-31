package document_test

import (
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
)

// An entry that examined no input stays at the start of a deletion, and one at its end moves there. The memo
// keeps one entry of each key, so that neither the deletions at one position nor the parses between them make
// the chain of the position grow (spec/runtime/documents.md, Retained Storage).
func TestDocumentDeletionsKeepOneEntryOfEachKey(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = (r "x")* r "."
rule r = s => "r"
rule s = "" => "s"`)
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		open := func(text string) (entries func() int, edit func(start, end int, with string), parse func()) {
			d, err := prog.NewDocumentWith("main", text, base)
			if err != nil {
				t.Fatal(err)
			}
			edit = func(start, end int, with string) {
				if err := d.Edit(start, end, with); err != nil {
					t.Fatal(err)
				}
			}
			parse = func() {
				if _, err := d.Parse(); err != nil {
					t.Fatal(err)
				}
			}
			parse()
			return d.Memo().Len, edit, parse
		}
		for _, k := range []int{100, 200, 800} {
			entries, edit, _ := open(strings.Repeat("x", k) + ".")
			for range k {
				edit(0, 1, "")
			}
			if n := entries(); n > 3 {
				t.Errorf("%d entries after %d deletions of the first unit, want at most one of each of the 3 rules", n, k)
			}
		}
		entries, edit, parse := open("xx.")
		before := 0
		for i := range 100 {
			edit(1, 1, "x")
			parse()
			edit(1, 2, "")
			parse()
			if n := entries(); i == 0 {
				before = n
			} else if n > before {
				t.Fatalf("%d entries after %d insertions and deletions with a parse after each, %d after one", n, i+1, before)
			}
		}
	})
}
