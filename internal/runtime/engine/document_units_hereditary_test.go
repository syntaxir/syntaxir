package engine

import (
	"strings"
	"testing"
)

// TestDocumentUnitsAtMostFromScratchHereditary checks item 1 of the bound of a Document parse
// (spec/runtime/documents.md#bound-of-a-document-parse) on two grammars where an entry that an
// edit drops lies within an entry that the edit keeps: the parse after the edit must count at
// most the units of a parse of its text from scratch, and give the same result, on each backend.
//
//   - errorWithin: the outcome of a covering call has no recovered error, while a call within it,
//     which a later alternative backtracks over, held one.
//   - positionWithin: a repetition resumes whole at an edit that changes no length, while the
//     entries of the calls within it read a position.
func TestDocumentUnitsAtMostFromScratchHereditary(t *testing.T) {
	type edit struct {
		a, b int
		repl string
	}
	cases := []struct {
		name, src, text string
		edits           []edit
	}{
		{
			name: "errorWithin",
			src: `rule main = !b !b ";" d (a / &b b "x") $$
rule a = b "!"
rule b = x:((e "zz") #recover(skip=[^;]+ ";")) => $x
rule e = "k"
rule d = [0-9]+`,
			text:  ";0k" + strings.Repeat("q", 50) + ";x",
			edits: []edit{{1, 2, "1"}, {1, 2, "11"}},
		},
		{
			name: "positionWithin",
			src: `rule main = !c !c !c d (l "!" / l2) $$
rule l = c*
rule l2 = &c c l2 / "x"
rule c = x:t [a-j] [a-j] [a-j] [a-j] [a-j] [a-j] [a-j] [a-j] [a-j] => $x.Start
rule t = [a-j]
rule d = [0-9]`,
			text:  "0" + strings.Repeat("abcdefghij", 20) + "x",
			edits: []edit{{0, 1, "1"}},
		},
	}
	for _, c := range cases {
		prog := mustCompile(t, c.src)
		for _, e := range c.edits {
			for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
				doc, err := prog.NewDocumentWith("main", c.text, ParseOptions{Backend: b})
				if err != nil {
					t.Fatal(err)
				}
				// The first parse of errorWithin recovers errors; only the parse after the edit is checked.
				_, _ = doc.ParseWith(doc.ParseDefaults())
				if err := doc.Edit(e.a, e.b, e.repl); err != nil {
					t.Fatal(err)
				}
				text := c.text[:e.a] + e.repl + c.text[e.b:]
				var u, u0 uint64
				o := doc.ParseDefaults()
				o.ComputeReport = &u
				got, gotErr := doc.ParseWith(o)
				want, wantErr := prog.ParseWith("main", text, ParseOptions{Backend: b, ComputeReport: &u0})
				if g, w := dump(t, got, gotErr), dump(t, want, wantErr); g != w {
					t.Errorf("%s %v edit %v: result\n%s\nwant\n%s", c.name, b, e, g, w)
				}
				if u > u0 {
					t.Errorf("%s %v edit %v: Document parse counted %d units, the parse from scratch %d", c.name, b, e, u, u0)
				}
			}
		}
	}
}
