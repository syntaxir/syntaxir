package engine

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestLenOfReusedNodeAfterEdit checks that len of a string node that a Document reuses after an edit
// before it measures the node's range at its shifted distance (the node is placed by the edit's bytes,
// and its width is the units of that range), in both position units. The node "日cd" holds three
// characters and five bytes; the edit removes the character before it, so the reused node must still
// measure three characters under CodePoints and five bytes under Bytes.
func TestLenOfReusedNodeAfterEdit(t *testing.T) {
	t.Parallel()
	var c codegentest.Case
	for _, x := range codegentest.GenCorpus(t) {
		if x.Name == "len of nodes and strings" {
			c = x
		}
	}
	prog := mustCompile(t, c.Src)
	for _, e := range []struct {
		unit    sxirinput.PositionUnit
		removed int // the length of the removed character in the unit
		wantI   int // the length of the node "日cd" in the unit
	}{
		{sxirinput.CodePoints, 1, 3},
		{sxirinput.Bytes, 2, 5},
	} {
		doc, err := prog.NewDocumentWith("main", "éab,日cd,12;x:y", ParseOptions{Unit: e.unit})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := doc.Parse(); err != nil {
			t.Fatal(err)
		}
		if err := doc.Edit(0, e.removed, ""); err != nil {
			t.Fatal(err)
		}
		n, err := doc.Parse()
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := n.Field("I").Value().(int); got != e.wantI {
			t.Errorf("%v: reused len of %q = %d, want %d", e.unit, "日cd", got, e.wantI)
		}
		fresh, err := prog.ParseWith("main", doc.Text(), ParseOptions{Unit: e.unit})
		if err != nil {
			t.Fatal(err)
		}
		if a, b := codegentest.ResultJSON(n, nil), codegentest.ResultJSON(fresh, nil); a != b {
			t.Errorf("%v: after the edit\n got  %s\n want %s", e.unit, a, b)
		}
	}
}
