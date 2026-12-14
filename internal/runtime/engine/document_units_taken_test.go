package engine

import "testing"

// TestDocumentFirstParseUnitsAtMostFromScratchTaken checks the first parse of a Document against the
// parse of its text from scratch (spec/runtime/parsing.md#compute-units) where the Document stores
// results that the parse from scratch does not: each call of b at a new position is a first call,
// which a parse from scratch leaves unstored and a Document stores, taking the entry of the error
// that b recovered. Taking it counts no unit, so the first parse counts at most the units of the
// parse from scratch (it counted 25 against 22 when each entry taken counted one).
func TestDocumentFirstParseUnitsAtMostFromScratchTaken(t *testing.T) {
	const src = `rule main = b b b $$
rule b = x:((e "zz") #recover(skip=[^;]+ ";")) => $x
rule e = "k"`
	const text = "kq;kq;kq;"
	prog := mustCompile(t, src)
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		doc, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: b})
		if err != nil {
			t.Fatal(err)
		}
		var u, u0 uint64
		o := doc.ParseDefaults()
		o.ComputeReport = &u
		got, gotErr := doc.ParseWith(o)
		want, wantErr := prog.ParseWith("main", text, ParseOptions{Backend: b, ComputeReport: &u0})
		if g, w := dump(t, got, gotErr), dump(t, want, wantErr); g != w {
			t.Errorf("%v: result\n%s\nwant\n%s", b, g, w)
		}
		if u > u0 {
			t.Errorf("%v: the first Document parse counted %d units, the parse from scratch %d", b, u, u0)
		}
	}
}
