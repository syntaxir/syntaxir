//go:build !sxir_budget_controls_reference

package document_test

import (
	"runtime"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/listreads"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestDocumentRunListUses checks that no use of the list that a resumed run builds writes the whole list out without
// counting it. It parses after edits of lists of two lengths: a use that no unit counts places about as many
// elements and allocates about as many bytes for both, and a use that reads every element counts at least a unit for
// each.
func TestDocumentRunListUses(t *testing.T) {
	if state.FlatDocumentRuns || !state.DocumentShifts {
		t.Skip("this build builds the lists of resumed runs element by element, or copies what an edit moved")
	}
	const rules = `
rule items = x*
rule named = l:x*
rule alias = items
rule field F = xs:x* => F{N: len($xs)}
rule x = [a-z]
type F = { N int }
`
	const short, long = 1000, 16000
	type work struct {
		placed, bytes int
		units         uint64
	}
	for _, c := range []struct {
		name, main string
		whole      bool // the action reads every element, which the units count
	}{
		{"no action", `"-"* x* ";"`, false},
		{"rule", `"-"* items ";"`, false},
		{"alias of a rule", `"-"* alias ";"`, false},
		{"capture of a rule", `"-"* named ";"`, false},
		{"struct", `"-"* field ";"`, false},
		{"returned", `"-"* xs:x* ";" $$ => $xs`, false},
		{"returned from a rule", `"-"* xs:items ";" $$ => $xs`, false},
		{"element of a list", `"-"* xs:x* ";" $$ => list($xs, $xs)`, false},
		{"optional", `"-"* xs:(x*)? ";" $$ => len($xs)`, false},
		{"group", `"-"* xs:(x* ";") $$ => len($xs)`, false},
		{"len", `"-"* xs:x* ";" $$ => len($xs)`, false},
		{"first", `"-"* xs:x* ";" $$ => text($xs[0])`, false},
		{"last", `"-"* xs:x* ";" $$ => text($xs[len($xs) - 1])`, false},
		{"cast to []_", `"-"* xs:x* ";" $$ => len($xs.(node[[]_]))`, false},
		{"map", `"-"* xs:x* ";" $$ => map($xs, (x) => 1)`, true},
		{"concat", `"-"* xs:x* ";" $$ => concat($xs, $xs)`, true},
		{"cast of every element", `"-"* xs:x* ";" $$ => len($xs.(node[[]node[_]]))`, true},
	} {
		prog := mustCompile(t, "@start\nrule main = "+c.main+rules)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			for _, e := range listreads.Edits {
				measure := func(n int) (w work) {
					var units uint64
					o := ParseOptions{Backend: backend, ComputeReport: &units}
					text := strings.Repeat("a", n) + ";"
					d, err := prog.NewDocumentWith("main", text, o)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := d.Parse(); err != nil {
						t.Fatalf("%s: %v", c.name, err)
					}
					// The second edit moves a list that is in chunks already.
					for range 2 {
						start, end := e.Span(0, n)
						if err := d.Edit(start, end, e.Text); err != nil {
							t.Fatal(err)
						}
						text = text[:start] + e.Text + text[end:]
						var before, after runtime.MemStats
						runtime.ReadMemStats(&before)
						got, err := d.ParseWithCapture(o, func(p *state.Parser, _ value.Node, err error) error {
							w.placed = p.NodeChunks // each node of a reparse has a chunk of its own
							return err
						})
						runtime.ReadMemStats(&after)
						w.bytes, w.units = int(after.TotalAlloc-before.TotalAlloc), units
						want, wantErr := prog.ParseWith("main", text, ParseOptions{Backend: backend})
						if g, w := resultJSON(got, err), resultJSON(want, wantErr); g != w {
							t.Fatalf("%s, %s, %s: the Document gives %.200s, a parse from scratch %.200s", c.name, backend, e.Name, g, w)
						}
					}
					return w
				}
				a, b := measure(short), measure(long)
				switch {
				case c.whole:
					if b.units < a.units+long-short {
						t.Errorf("%s, %s, %s: %d units for %d elements and %d for %d, want one more for each element",
							c.name, backend, e.Name, a.units, short, b.units, long)
					}
				case b.placed > a.placed+32 || b.bytes > a.bytes+4*(long-short):
					// The paths of a tree with one more level take a few KB. A copy of the slots takes 8 bytes for each element.
					t.Errorf("%s, %s, %s: places %d nodes and allocates %d bytes for %d elements, and %d and %d for %d",
						c.name, backend, e.Name, a.placed, a.bytes, short, b.placed, b.bytes, long)
				}
			}
		}
	}
}
