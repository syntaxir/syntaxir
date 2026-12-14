package libgo

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestDocumentTokenTextOwnsItsBytes checks the text a Document parse builds for a token (Parser.Text):
// it is a copy, made with one allocation of exactly the token's bytes, so that a node built from it keeps
// only its own bytes and not the chunk version it was read from.
// The copy is taken for a token inside one chunk and for a token across chunks alike.
func TestDocumentTokenTextOwnsItsBytes(t *testing.T) {
	text := strings.Repeat("ab;", 3*docChunkTarget/3*2)
	d := testDocumentState(&Rule{Name: "main"}, text, sxirinput.Bytes)
	if len(d.chunks) < 2 || len(d.chunks[0].s) < 1024 {
		t.Fatalf("fixture has %d chunks, first of %d bytes; want two chunks and a first of at least 1024 bytes", len(d.chunks), len(d.chunks[0].s))
	}
	p := &Parser{Document: d}
	p.useDocumentInput(d)
	within := func(a, b int) {
		t.Helper()
		got := p.Text(a, b)
		if got != text[a:b] {
			t.Fatalf("text [%d,%d) = %q, want %q", a, b, got, text[a:b])
		}
		c := d.chunks[d.chunkAtOffset(a)]
		if b <= c.off+len(c.s) && unsafe.StringData(got) == unsafe.StringData(c.s[a-c.off:]) {
			t.Fatalf("text [%d,%d) is a slice of its chunk", a, b)
		}
	}
	within(0, 1)
	within(5, 1024)
	// Across the boundary of the first chunk.
	cut := d.chunks[0].off + len(d.chunks[0].s)
	within(cut-3, cut+3)
	within(cut-1000, cut+1000)
	// Each token takes one allocation: the copy.
	for _, r := range [][2]int{{0, 3}, {7, 1024}, {cut - 1000, cut + 1000}} {
		allocs := testing.AllocsPerRun(20, func() { _ = p.Text(r[0], r[1]) })
		if allocs != 1 {
			t.Errorf("text [%d,%d) allocates %v times, want 1", r[0], r[1], allocs)
		}
	}
	// The copy allocates exactly the token's bytes: a 1024-byte token is a 1024-byte size class, so the
	// total allocation per call is the token length.
	const calls = 1000
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range calls {
		_ = p.Text(5, 5+1024)
	}
	runtime.ReadMemStats(&after)
	if per := (after.TotalAlloc - before.TotalAlloc) / calls; per != 1024 {
		t.Errorf("a 1024-byte token allocates %d bytes per call, want 1024", per)
	}
}

// TestOrdinaryTokenTextReadsInPlace checks that an ordinary parse does not copy a token: its text is a
// slice of the source, with no allocation. The copy of a Document token is taken only in Document parses.
func TestOrdinaryTokenTextReadsInPlace(t *testing.T) {
	text := strings.Repeat("ab;", 4096)
	p := &Parser{Src: text, n: len(text), posFast: len(text)}
	for _, r := range [][2]int{{0, 3}, {7, 1024}, {len(text) - 3, len(text)}} {
		got := p.Text(r[0], r[1])
		if got != text[r[0]:r[1]] || unsafe.StringData(got) != unsafe.StringData(text[r[0]:]) {
			t.Fatalf("text [%d,%d) is not a slice of the source", r[0], r[1])
		}
		if allocs := testing.AllocsPerRun(20, func() { _ = p.Text(r[0], r[1]) }); allocs != 0 {
			t.Errorf("text [%d,%d) of an ordinary parse allocates %v times, want 0", r[0], r[1], allocs)
		}
	}
}
