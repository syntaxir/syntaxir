package libgo

import (
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
	"unsafe"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestDocumentEditSplicesText applies random edits with multi-byte characters and invalid UTF-8 to
// CodePoints Documents, short and longer than a few chunks, and checks after each the text that the
// Document keeps (document_text.go) against the edited text: the chunks that hold it, the offsets of
// the edit, the token text of random ranges of offsets and the whole text, which a parse reads.
func TestDocumentEditSplicesText(t *testing.T) {
	pieces := []string{"", "a", "é", "世", "😀", "\xff", "ab\xe2\x82", "\x82c", "xyz", "é世😀a", strings.Repeat("q", 3*docChunkTarget)}
	for _, initial := range []string{"", "aé世", strings.Repeat("aé世", docChunkTarget), strings.Repeat("ab", 3*docChunkTarget)} {
		r := rand.New(rand.NewPCG(3, uint64(len(initial))))
		d := testDocumentState(&Rule{Name: "main"}, initial, sxirinput.CodePoints)
		want := []rune(initial)
		checkDocumentText(t, d, want)
		for step := range documentEditSteps {
			// Edits that grow the text alternate with edits that shrink it.
			start := r.IntN(len(want) + 1)
			end, text := start+r.IntN(min(2, len(want)-start)+1), pieces[r.IntN(len(pieces))]
			if (step/30)%2 == 1 {
				end, text = start+r.IntN(min(3*docChunkMin, len(want)-start)+1), ""
			}
			ed, err := d.editReuse(start, end, text)
			if err != nil {
				t.Fatalf("edit %d: %v", step, err)
			}
			// Each invalid byte converts to one replacement character.
			rs := []rune(text)
			soff, eoff := len(string(want[:start])), len(string(want[:end]))
			if wantEd := newDocumentEdit(soff, eoff, len(string(rs))-(eoff-soff), len(rs)-(end-start)); ed != wantEd {
				t.Fatalf("edit %d: %+v, want %+v", step, ed, wantEd)
			}
			want = slices.Concat(want[:start], rs, want[end:])
			checkDocumentText(t, d, want)
			p := &Parser{Document: d}
			p.useDocumentInput(d)
			whole := string(want)
			if p.Src != whole || p.n != len(whole) {
				t.Fatalf("edit %d: a parse reads %d bytes, want %d", step, p.n, len(whole))
			}
			for range 8 {
				a := r.IntN(len(want) + 1)
				b := a + r.IntN(min(2*docChunkTarget, len(want)-a)+1)
				oa, ob := len(string(want[:a])), len(string(want[:b]))
				got := p.Text(oa, ob)
				if got != whole[oa:ob] {
					t.Fatalf("edit %d: text [%d,%d) = %q, want %q", step, oa, ob, got, whole[oa:ob])
				}
				// The text within a chunk shares the chunk, not the text the parse reads.
				if oa < ob {
					if c := d.chunks[d.chunkAtOffset(oa)]; ob <= c.off+len(c.s) && unsafe.StringData(got) != unsafe.StringData(c.s[oa-c.off:]) {
						t.Fatalf("edit %d: text [%d,%d) is not a slice of its chunk", step, oa, ob)
					}
				}
				if got := d.offsetAt(a); got != oa {
					t.Fatalf("edit %d: offsetAt(%d) = %d, want %d", step, a, got, oa)
				}
				// The parse converts through the chunks, the ASCII prefix and the ASCII run after
				// its last conversion, in both directions.
				if got := d.positionOf(oa); got != a {
					t.Fatalf("edit %d: positionOf(%d) = %d, want %d", step, oa, got, a)
				}
				if got, gotEnd := p.position(oa), p.position(ob); got != a || gotEnd != b {
					t.Fatalf("edit %d: positions of [%d,%d) = [%d,%d), want [%d,%d)", step, oa, ob, got, gotEnd, a, b)
				}
				if got := p.offsetOf(b); got != ob {
					t.Fatalf("edit %d: offsetOf(%d) = %d, want %d", step, b, got, ob)
				}
			}
			if d.currentText() != string(want) {
				t.Fatalf("edit %d: the text differs from the edited text", step)
			}
		}
	}
}

// checkDocumentText checks the length and the chunks of d against the text want: the chunks hold the
// text in order, each with its offset, position, length and offsets, and none is empty or longer
// than twice the target length and the length that an edit joins to a neighbor.
func checkDocumentText(t *testing.T, d *documentState, want []rune) {
	t.Helper()
	if d.length != len(want) {
		t.Fatalf("the text has %d code points, want %d", d.length, len(want))
	}
	at, off, offs := 0, 0, 0
	var text strings.Builder
	for i, c := range d.chunks {
		if c.start != at || c.off != off || c.n != utf8.RuneCountInString(c.s) || c.n == 0 || c.n > 2*docChunkTarget+docChunkMin {
			t.Fatalf("chunk %d of %d: start %d (want %d), offset %d (want %d), %d code points, %d bytes", i, len(d.chunks), c.start, at, c.off, off, c.n, len(c.s))
		}
		if (c.index == nil) != (len(c.s) == c.n) {
			t.Fatalf("chunk %d: blocks %v for %d bytes of %d code points", i, c.index != nil, len(c.s), c.n)
		}
		if c.index != nil {
			// The blocks equal those of the chunk's text built from scratch: an edit keeps no
			// stale block of a chunk it rewrites.
			fresh := docChunk{s: c.s, n: c.n}
			fresh.indexChunk()
			if !slices.Equal(c.index, fresh.index) {
				t.Fatalf("chunk %d: blocks differ from those built from its text", i)
			}
		}
		rs := []rune(c.s)
		for j := 0; j <= c.n; j++ {
			b := len(string(rs[:j]))
			if got := c.byteAt(j); got != b {
				t.Fatalf("chunk %d: code point %d at byte %d, want %d", i, j, got, b)
			}
			if got := d.positionOf(c.off + b); got != at+j {
				t.Fatalf("chunk %d: offset %d at position %d, want %d", i, c.off+b, got, at+j)
			}
		}
		at += c.n
		off += len(c.s)
		offs += len(c.index)
		if nb := c.blocks(); c.index != nil && len(c.index) != nb+(nb+1)/2 {
			t.Fatalf("chunk %d: %d index words for %d blocks", i, len(c.index), nb)
		}
		text.WriteString(c.s)
	}
	if at != len(want) || text.String() != string(want) {
		t.Fatalf("the chunks hold %d code points, want %d", at, len(want))
	}
	if offs != d.indexWords {
		t.Fatalf("%d index words counted, want %d", d.indexWords, offs)
	}
}

// TestDocumentEditTextEdges checks the edits that the random edits of TestDocumentEditSplicesText
// reach only by chance: a span across a chunk boundary, edits at the end of the text, an empty edit,
// the offsets of a chunk rebuilt when it gains or loses its only non-ASCII code point, and the join of
// a chunk shorter than docChunkMin to its next or, for the last chunk, its previous neighbor.
func TestDocumentEditTextEdges(t *testing.T) {
	ascii := strings.Repeat("ab", 3*docChunkTarget/2)
	type edit struct {
		start, end int
		text       string
	}
	for _, tc := range []struct {
		name    string
		initial string
		// edits are applied in order; chunks is the number of chunks after the last one, or -1.
		edits  []edit
		chunks int
	}{
		{"a span across a chunk boundary", ascii, []edit{{docChunkTarget - 2, docChunkTarget + 2, "é世"}}, 2},
		{"a span of whole chunks", ascii, []edit{{1, 3*docChunkTarget - 1, "x"}}, 1},
		{"an insertion at the end", ascii, []edit{{3 * docChunkTarget, 3 * docChunkTarget, "世😀"}}, 3},
		{"a deletion at the end", ascii, []edit{{3*docChunkTarget - 5, 3 * docChunkTarget, ""}}, 3},
		{"an insertion into an empty text", "", []edit{{0, 0, "é"}}, 1},
		{"a deletion of the whole text", ascii, []edit{{0, 3 * docChunkTarget, ""}}, 0},
		{"an empty edit", ascii, []edit{{docChunkTarget, docChunkTarget, ""}}, 3},
		{"an empty edit of an empty text", "", []edit{{0, 0, ""}}, 0},
		{"a chunk gains offsets", ascii, []edit{{10, 11, "é"}}, 3},
		{"a chunk loses its offsets", ascii, []edit{{10, 11, "é"}, {10, 11, "a"}}, 3},
		{"a non-ASCII chunk rebuilt", strings.Repeat("aé世", docChunkTarget), []edit{{5, 6, "q"}, {docChunkTarget, docChunkTarget + 1, "😀😀"}}, 3},
		{"a short chunk joins its next", ascii, []edit{{docChunkTarget + 1, 2*docChunkTarget - 1, ""}}, 2},
		{"a short last chunk joins its previous", ascii, []edit{{2*docChunkTarget + 1, 3 * docChunkTarget, ""}}, 2},
		{"a short single chunk stays", "abc", []edit{{1, 2, ""}}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := testDocumentState(&Rule{Name: "main"}, tc.initial, sxirinput.CodePoints)
			want := []rune(tc.initial)
			for i, e := range tc.edits {
				before := len(d.chunks)
				if err := d.edit(e.start, e.end, e.text); err != nil {
					t.Fatalf("edit %d: %v", i, err)
				}
				want = slices.Concat(want[:e.start], []rune(e.text), want[e.end:])
				checkDocumentText(t, d, want)
				if e.start == e.end && e.text == "" && len(d.chunks) != before {
					t.Fatalf("edit %d: an empty edit changed the chunks from %d to %d", i, before, len(d.chunks))
				}
			}
			if tc.chunks >= 0 && len(d.chunks) != tc.chunks {
				t.Fatalf("%d chunks, want %d", len(d.chunks), tc.chunks)
			}
			if d.currentText() != string(want) {
				t.Fatalf("the text differs from the edited text")
			}
		})
	}
}

// TestDocumentEditCopiesNoText checks that an edit of a long Document, with the input of the parse
// after it, allocates nothing in proportion to the text: the edit rebuilds the chunks it touches and
// changes the buffer in place, the parse reads the buffer, which nothing joins or copies, and
// converts its offsets through the chunks, which nothing indexes again. It counts the bytes that the
// edits allocate, which do not depend on timing.
func TestDocumentEditCopiesNoText(t *testing.T) {
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		text := strings.Repeat("aé世😀 ", 1<<17)
		d := testDocumentState(&Rule{Name: "main"}, text, unit)
		p := &Parser{Document: d}
		// Each edit starts at a character boundary in both units: at the start of a repetition.
		period := d.length / (1 << 17)
		mid := d.length / 2 / period * period
		step := func(i int) {
			at := mid + period*(i%7)
			if err := d.edit(at, at, "é"); err != nil {
				t.Fatal(err)
			}
			if err := d.edit(at, at+d.unitsOf("é"), ""); err != nil {
				t.Fatal(err)
			}
			p.useDocumentInput(d)
			if p.n != len(text) || p.position(p.n/2+i) < 0 {
				t.Fatalf("a parse reads %d bytes, want %d", p.n, len(text))
			}
		}
		// The first edit copies the text as given into the buffer that the later edits change.
		step(0)
		const edits = 64
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for i := range edits {
			step(i)
		}
		runtime.ReadMemStats(&after)
		// Two edits and a parse input each round; each edit rebuilds at most a few chunks.
		if per := (after.TotalAlloc - before.TotalAlloc) / edits; per > uint64(len(text)/16) {
			t.Errorf("%v: an edit round allocates %d bytes for a text of %d bytes", unit, per, len(text))
		}
		if d.currentText() != text {
			t.Fatalf("%v: the edits did not restore the text", unit)
		}
	}
}
