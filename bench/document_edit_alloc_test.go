package bench

import (
	"fmt"
	"testing"

	count "syntaxir.dev/sxir/internal/bench/allocs"
)

// editAllocLines are the sizes of the documents of TestDocumentEditAllocationsAreLogarithmic: 1x, 2x
// and 4x.
var editAllocLines = [3]int{1000, 2000, 4000}

// editAllocPerDoubling is how many more objects an edit and its reparse may allocate for each doubling of
// the document: the path that a split or a join copies gains a level in each tree that it touches (the
// record of the run, the list, the memo). A cost in proportion to the part of the text after the edit
// allocates thousands more, and its growth doubles with the size, which editAllocStep catches.
const editAllocPerDoubling = 128

// editAllocStep is how much the growth from 2x to 4x may exceed the growth from 1x to 2x: a logarithmic
// cost grows by the same amount for each doubling, a linear one by twice as much.
const editAllocStep = 32

// editAllocLinearByDesign names the rows whose objects grow with the document before and after the
// sharing of moved spans, each with its reason. The bound does not hold them: a regression there is
// measured by the benchmarks of the window.
var editAllocLinearByDesign = map[string]string{
	"bytecode":                        "the VMs hand out the values of a replayed span one at a time (R190, Scope)",
	"iterative":                       "the VMs hand out the values of a replayed span one at a time (R190, Scope)",
	"generated-typed/length-changing": "a typed Document copies the typed values that an edit moves (record 082, Decision 3)",
}

// editAllocPairObjects returns the objects that an edit near the start of a document of lines lines
// allocates together with the reparse after it, for the target, as an insertion and the removal of
// the same digit: the text is the input again after the pair, so that the measurement can repeat it. An
// edit at the start moves every element after it, which is the most that a length-changing edit
// moves. The setup (opening the Document and its first parse) is not counted.
func editAllocPairObjects(t *testing.T, g *docGrammar, target docTarget, lines int, lengthChanging bool) (objects, bytes uint64) {
	t.Helper()
	input := g.input(lines)
	at := numberDigits(g, input)
	if len(at) == 0 {
		t.Fatal("no digits to edit")
	}
	p := at[0]
	doc, err := target.open(input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := doc.parse(); err != nil {
		t.Fatal(err)
	}
	var pair []docEdit
	if lengthChanging {
		pair = []docEdit{{p, p, "5"}, {p, p + 1, ""}}
	} else {
		pair = []docEdit{{p, p + 1, "5"}, {p, p + 1, string([]rune(input)[p])}}
	}
	work := func() {
		for _, e := range pair {
			if err := doc.edit(e.start, e.end, e.text); err != nil {
				t.Fatal(err)
			}
			if _, err := doc.parse(); err != nil {
				t.Fatal(err)
			}
		}
	}
	return count.Least(2, 3, work)
}

// editAllocGrows reports whether the objects of an edit pair at 1x, 2x and 4x the size grow by more
// than the levels of the trees.
func editAllocGrows(objs [3]uint64) bool {
	a, b, c := int64(objs[0]), int64(objs[1]), int64(objs[2])
	return c > a+2*editAllocPerDoubling || c-b > b-a+editAllocStep
}

// TestEditAllocationBoundCatchesLinearCosts is the negative control of the bound: the objects of a
// parse of the whole text, which is what an edit costs when nothing of the old parse is shared, grow
// with the size, and editAllocGrows must say so, for each grammar and target. A bound that passed
// them would pass the cost in proportion to the text after the edit as well.
func TestEditAllocationBoundCatchesLinearCosts(t *testing.T) {
	if testing.Short() {
		t.Skip("measures documents of thousands of lines")
	}
	for i := range docGrammars {
		g := &docGrammars[i]
		for _, target := range docTargets(t, g) {
			t.Run(g.name+"/"+target.name, func(t *testing.T) {
				var objs [3]uint64
				for k, lines := range editAllocLines {
					input := g.input(lines)
					objs[k], _ = count.Least(2, 3, func() {
						// A new Document has nothing to reuse: its first parse is the whole text.
						d, err := target.open(input)
						if err != nil {
							t.Fatal(err)
						}
						if _, err := d.parse(); err != nil {
							t.Fatal(err)
						}
					})
				}
				t.Logf("objects per whole parse at %v lines: %v", editAllocLines, objs)
				if !editAllocGrows(objs) {
					t.Errorf("objects of a whole parse at %v lines: %v; the bound of edits accepts them", editAllocLines, objs)
				}
			})
		}
	}
}

// TestDocumentEditAllocationsAreLogarithmic holds the bound of record 082's and 081's reuse in
// allocations: an edit near the start of a document, and the reparse after it, allocate at most a
// logarithmic number of objects more when the document is four times larger, on every Document
// backend and the generated parsers, for edits of the same length and for length-changing edits. The
// reuse of the text after the edit is by spans that the records and the lists share, not by copying
// the elements, so the objects of an edit do not grow with the document except by the levels of the
// trees. The counts are exact (internal/bench/allocs), so the verdict does not depend on the load.
func TestDocumentEditAllocationsAreLogarithmic(t *testing.T) {
	if testing.Short() {
		t.Skip("measures documents of thousands of lines")
	}
	for i := range docGrammars {
		g := &docGrammars[i]
		for _, target := range docTargets(t, g) {
			for _, lengthChanging := range []bool{false, true} {
				kind := "same-length"
				if lengthChanging {
					kind = "length-changing"
				}
				t.Run(fmt.Sprintf("%s/%s/%s", g.name, kind, target.name), func(t *testing.T) {
					var objs [3]uint64
					for k, lines := range editAllocLines {
						objs[k], _ = editAllocPairObjects(t, g, target, lines, lengthChanging)
					}
					t.Logf("objects per edit pair at %v lines: %v", editAllocLines, objs)
					if why, ok := editAllocLinearByDesign[target.name]; ok || editAllocLinearByDesign[target.name+"/"+kind] != "" {
						if !ok {
							why = editAllocLinearByDesign[target.name+"/"+kind]
						}
						t.Skipf("grows with the document by design: %s", why)
					}
					if editAllocGrows(objs) {
						t.Errorf("objects per edit pair at %v lines: %v; want at most %d more than at %d lines, and the growth from 2x to 4x at most %d more than from 1x to 2x (a cost in proportion to the text after the edit)",
							editAllocLines, objs, 2*editAllocPerDoubling, editAllocLines[0], editAllocStep)
					}
				})
			}
		}
	}
}
