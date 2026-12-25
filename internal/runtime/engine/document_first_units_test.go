package engine

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// firstUnits parses text with prog once from scratch and once as the first parse of a new Document, on
// back, and returns the compute units of each, failing the test unless both give the same result.
func firstUnits(t *testing.T, prog *Program, text string, back Backend) (fresh, doc uint64) {
	t.Helper()
	o := ParseOptions{Backend: back, Unit: input.Bytes}
	of := o
	of.ComputeReport = &fresh
	want, werr := prog.ParseWith("main", text, of)
	d, err := prog.NewDocumentWith("main", text, o)
	if err != nil {
		t.Fatal(err)
	}
	od := o
	od.ComputeReport = &doc
	got, gerr := d.ParseWith(od)
	if g, w := dump(t, got, gerr), dump(t, want, werr); g != w {
		t.Fatalf("%v: the Document parses\n%s\nwhere the parse from scratch gives\n%s", back, g, w)
	}
	return fresh, doc
}

// TestDocumentFirstParseTakesRecoveredErrorsFree checks that the first parse of a Document counts at
// most the units of the parse from scratch where a memoized rule recovers errors
// (spec/runtime/documents.md, Bound, item 1). The parse from scratch defers the memoization of item
// to its second call at a position, so it neither stores nor takes the error that item recovers;
// the Document stores every first call, and its store must take the error at no unit
// (codegentest.FirstParseUnitsCases). The generated Go and TypeScript Documents count as the engine's
// on the same cases.
func TestDocumentFirstParseTakesRecoveredErrorsFree(t *testing.T) {
	for _, c := range codegentest.FirstParseUnitsCases {
		prog := mustCompile(t, c.Grammar)
		for _, back := range []Backend{Closure, Bytecode, BytecodeIterative} {
			t.Run(fmt.Sprintf("%s/%v", c.Name, back), func(t *testing.T) {
				fresh, doc := firstUnits(t, prog, c.Text, back)
				t.Logf("units: from scratch %d, first parse of the Document %d", fresh, doc)
				if doc > fresh {
					t.Errorf("the first parse of the Document counts %d units, the parse from scratch %d", doc, fresh)
				}
			})
		}
	}
}

// TestDocumentFirstParseCountsWalkKeysAtMostTheRest checks that the first parse of a Document counts
// at most the units of the parse from scratch where the walks of a run site keyed by a string variable
// take records that the parse from scratch has not made (codegentest.WalkKeyUnitsCases): a walk that
// takes a record counts its key, but at most the record's bound on what a walk that evaluates the rest
// counts: one unit for each iteration, and where the walk would take the record of a later position,
// at most that position's key.
func TestDocumentFirstParseCountsWalkKeysAtMostTheRest(t *testing.T) {
	for _, c := range codegentest.WalkKeyUnitsCases {
		prog := mustCompile(t, c.Grammar)
		for _, back := range []Backend{Closure, Bytecode, BytecodeIterative} {
			t.Run(fmt.Sprintf("%s/%v", c.Name, back), func(t *testing.T) {
				fresh, doc := firstUnits(t, prog, c.Text, back)
				t.Logf("units: from scratch %d, first parse of the Document %d", fresh, doc)
				if doc > fresh {
					t.Errorf("the first parse of the Document counts %d units, the parse from scratch %d", doc, fresh)
				}
			})
		}
	}
}
