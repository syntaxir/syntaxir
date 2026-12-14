package libgo

import (
	"slices"
	"testing"
	"unsafe"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestDocumentKeepSetsAreExact checks the expectation sets that a Document parse keeps (Parser.Keep):
// each set is an array of its own length, so a set held by a memo entry pins no other set, and the
// memory count charges the bytes of the set. An ordinary parse keeps its sets in the arena, which
// charges whole chunks, as before. The sets hold the same IDs either way.
func TestDocumentKeepSetsAreExact(t *testing.T) {
	d := testDocumentState(&Rule{Name: "main"}, "ab", sxirinput.Bytes)
	p := &Parser{Document: d}
	a := p.Keep([]ExpID{1, 2, 3})
	b := p.Keep([]ExpID{4, 5})
	if !slices.Equal(a, []ExpID{1, 2, 3}) || !slices.Equal(b, []ExpID{4, 5}) {
		t.Fatalf("sets hold %v and %v", a, b)
	}
	if cap(a) != len(a) || cap(b) != len(b) {
		t.Fatalf("sets of length %d and %d have capacities %d and %d; a set must be exact", len(a), len(b), cap(a), cap(b))
	}
	if unsafe.SliceData(a) == unsafe.SliceData(b) {
		t.Fatal("two sets share an array")
	}
	if got, want := p.memUsed, uint64(3+2)*expIDBytes; got != want {
		t.Fatalf("memory used %d bytes for the sets, want %d", got, want)
	}
	// A set equal to the last kept one is returned again, as before.
	if c := p.Keep([]ExpID{4, 5}); unsafe.SliceData(c) != unsafe.SliceData(b) {
		t.Fatal("a repeated set is kept again")
	}

	// An ordinary parse keeps both sets in its arena: the memory count charges the chunk once.
	q := &Parser{}
	x := q.Keep([]ExpID{1, 2, 3})
	y := q.Keep([]ExpID{4, 5})
	if !slices.Equal(x, []ExpID{1, 2, 3}) || !slices.Equal(y, []ExpID{4, 5}) {
		t.Fatalf("ordinary sets hold %v and %v", x, y)
	}
	if want := uint64(cap(q.arena)) * expIDBytes; q.memUsed != want {
		t.Fatalf("ordinary parse charges %d bytes, want the arena chunk of %d", q.memUsed, want)
	}
}
