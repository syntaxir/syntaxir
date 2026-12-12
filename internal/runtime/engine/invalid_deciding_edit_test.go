package engine

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestEditOfInvalidDecidingByte checks that an edit of the byte that decided an invalid character
// (the \x82 of "\xe2\x82A", which the literal "é" examined) makes a document's next parse equal to a
// fresh parse. The first parse fails at the invalid character; the edit replaces both of its bytes
// with "é", so the failure must not be reused.
func TestEditOfInvalidDecidingByte(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "rule main = \"ab\" \"é\" \"A\"\n")
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		doc, err := prog.NewDocumentWith("main", "ab\xe2\x82A", ParseOptions{Unit: unit})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := doc.Parse(); err == nil {
			t.Fatalf("%v: the first parse of an invalid character succeeded", unit)
		}
		if err := doc.Edit(2, 4, "é"); err != nil {
			t.Fatal(err)
		}
		n, err := doc.Parse()
		if err != nil {
			t.Fatalf("%v: parse after the edit: %v", unit, err)
		}
		fresh, err := prog.ParseWith("main", doc.Text(), ParseOptions{Unit: unit})
		if err != nil {
			t.Fatal(err)
		}
		if a, b := codegentest.ResultJSON(n, nil), codegentest.ResultJSON(fresh, nil); a != b {
			t.Errorf("%v: after the edit\n got  %s\n want %s", unit, a, b)
		}
	}
}
