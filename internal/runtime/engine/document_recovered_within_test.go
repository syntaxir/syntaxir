package engine

import (
	"strings"
	"testing"
)

// recoveredWithinSessions are Documents whose results contain a recovery that their outcomes do not
// keep: an entry or a recorded element whose evaluation recovered an error, in itself or in anything
// that it evaluated or reused, is dropped by an edit before it (spec/runtime/documents.md, Reuse
// Model), like the entries within it. Keeping it instead hides the evaluations that store those
// entries, and a later call that a parse from scratch answers from them is evaluated again.
//
//   - lookahead: the recovery is inside a lookahead of the kept entry.
//   - reused: the kept entry reused the entry that recovered, after an edit within its range had it
//     evaluated again (rec.inherit for a memo entry).
//   - run: the recovery is inside the elements of a recorded run, which a run after an edit before
//     it resumes moved (run.oldRecovered).
//   - run reused: a run resumed elements that recovered before an edit within the entry of the rule
//     that holds the run (rec.inherit for an element of a run).
//
// Each step is applied to the Document in order, and every parse after an edit must count at most
// the units of a parse of its text from scratch, and give the same result.
var recoveredWithinSessions = []struct {
	name, src, text string
	edits           []docEdit
}{
	{
		name: "lookahead",
		src: `rule main = !b !b ";" d (a / &b b "x") $$
rule a = &b "!"
rule b = x:((e "zz") #recover(skip=[^;]+ ";")) => $x
rule e = "k"
rule d = [0-9]+`,
		text:  ";0k" + strings.Repeat("q", 50) + ";x",
		edits: []docEdit{{1, 2, "11"}},
	},
	{
		name: "reused",
		src: `rule main = ";" d (x "?" / b [a-z]*) $$
rule x = b "m" "n"*
rule b = x:((e "zz") #recover(skip=[^;]+ ";")) => $x
rule e = "k"
rule d = [0-9]+`,
		text:  ";0k" + strings.Repeat("q", 50) + ";mnnnn",
		edits: []docEdit{{57, 58, "nn"}, {1, 2, "11"}},
	},
	{
		name: "run",
		src: `rule main = d (l "!" / l2) $$
rule l = s*
rule l2 = (&b t)* "x"
rule s = b "!" / t
rule t = [a-z]+ ";"
rule b = x:((e "zz") #recover(skip=[^;]+ ";")) => $x
rule e = "k"
rule d = [0-9]+`,
		text:  "0" + strings.Repeat("kq;", 20) + "x",
		edits: []docEdit{{0, 1, "11"}},
	},
	{
		name: "run reused",
		src: `rule main = d (l "!" / l2) $$
rule l = s*
rule l2 = (&b t)* "m" "n"*
rule s = b "!" / t
rule t = [a-z]+ ";"
rule b = x:((e "zz") #recover(skip=[^;]+ ";")) => $x
rule e = "k"
rule d = [0-9]+`,
		text:  "0" + strings.Repeat("kq;", 20) + "mnnnn",
		edits: []docEdit{{63, 64, "nn"}, {0, 1, "11"}},
	},
}

type docEdit struct {
	a, b int
	repl string
}

// TestDocumentUnitsAtMostFromScratchRecoveredWithin checks item 1 of the bound of a Document parse
// (spec/runtime/documents.md#bound-of-a-document-parse) on recoveredWithinSessions, on each backend.
func TestDocumentUnitsAtMostFromScratchRecoveredWithin(t *testing.T) {
	for _, c := range recoveredWithinSessions {
		prog := mustCompile(t, c.src)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			doc, err := prog.NewDocumentWith("main", c.text, ParseOptions{Backend: b})
			if err != nil {
				t.Fatal(err)
			}
			_, _ = doc.ParseWith(doc.ParseDefaults())
			text := c.text
			for _, e := range c.edits {
				if err := doc.Edit(e.a, e.b, e.repl); err != nil {
					t.Fatal(err)
				}
				text = text[:e.a] + e.repl + text[e.b:]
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
