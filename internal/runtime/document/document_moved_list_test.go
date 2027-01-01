package document_test

import (
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestDocumentReadsMovedList checks that the parse after an edit before a list of lists builds as many
// nodes whatever the lengths of the lists, where an action indexes or casts the reused list once for each
// of a few elements of another: a read places what it takes of the list, not the list. The result is that
// of a parse from scratch.
func TestDocumentReadsMovedList(t *testing.T) {
	if !state.DocumentShifts {
		t.Skip("this build copies the nodes of a value that an edit moved")
	}
	const reads = 50
	for _, c := range []struct{ name, read string }{
		{"index", "$xs[0]"},
		{"index inside", "$xs[1][1]"},
		{"cast", "len($xs.(node[[]_]))"},
	} {
		prog := mustCompile(t, `rule main = "p"* ":" xs:items ":" ys:marks $$ => map($ys, (y) => `+c.read+`)
rule items = item+
rule item = as:[a-z]+ "," => $as
rule marks = "m"+`)
		budgetDocumentVariants(t, func(t *testing.T, o ParseOptions) {
			var first int
			for i, size := range []struct{ outer, inner int }{{100, 10}, {1000, 10}, {10000, 10}, {100, 1000}} {
				text := ":" + strings.Repeat(strings.Repeat("a", size.inner)+",", size.outer) + ":" + strings.Repeat("m", reads)
				d, err := prog.NewDocumentWith("main", text, o)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.Parse(); err != nil {
					t.Fatal(err)
				}
				if err := d.Edit(0, 0, "p"); err != nil {
					t.Fatal(err)
				}
				built := 0
				got, err := d.ParseWithCapture(o, func(p *state.Parser, _ value.Node, err error) error {
					// This parse gives each node storage of its own (state.Parser.OwnValues), a chunk each.
					built = p.NodeChunks
					return err
				})
				want, wantErr := prog.ParseWith("main", "p"+text, o)
				if g, w := resultJSON(got, err), resultJSON(want, wantErr); g != w {
					t.Fatalf("%s, lengths %v: the Document gives %s, a parse from scratch %s", c.name, size, g, w)
				}
				if i == 0 {
					first = built
				} else if built != first {
					t.Errorf("%s, lengths %v: the parse builds %d nodes, and %d for the shortest lists", c.name, size, built, first)
				}
			}
		})
	}
}
