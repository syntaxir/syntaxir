package state

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestOwnTextEqualsInputText edits texts of both units, held flat and in pieces, and compares each text of a
// parse whose values have storage of their own with the text of the input. The storage behind a text stays
// below 16 times its length, or below twice ownTextMax bytes, and is not that of the input.
func TestOwnTextEqualsInputText(t *testing.T) {
	inserted := []string{"", "x", "é", "世界", "\xff", "ab\xe2\x82", strings.Repeat("0123é", 900)}
	for _, unit := range []input.PositionUnit{input.Bytes, input.CodePoints} {
		for _, initial := range []string{"", "aé世", "a\xffb", strings.Repeat("aé世 ", 200), strings.Repeat("aé世 ", 3000)} {
			r := rand.New(rand.NewPCG(5, uint64(len(initial))))
			in := NewControlledDocumentInput(initial, unit, nil)
			for step := range 60 {
				n := in.Loaded()
				start := r.IntN(n + 1)
				end := start + r.IntN(min(40, n-start)+1)
				in.Replace(start, end, inserted[r.IntN(len(inserted))])
				n = in.Loaded()
				p := &Parser{Input: in}
				p.OwnValues()
				for range 12 {
					a := r.IntN(n + 1)
					b := a + r.IntN(min(5000>>r.IntN(12), n-a)+1)
					got, want := p.Text(a, b), in.Text(a, b)
					if got != want {
						t.Fatalf("%v, edit %d: text [%d,%d) = %q, want %q", unit, step, a, b, got, want)
					}
					if got != "" && unsafe.StringData(got) == unsafe.StringData(want) {
						t.Fatalf("%v, edit %d: text [%d,%d) is a part of the input", unit, step, a, b)
					}
				}
				for b, s := range p.own.blocks {
					if len(s) > 2*b.size {
						t.Fatalf("a block of size %d holds %d bytes", b.size, len(s))
					}
				}
			}
		}
	}
}

// TestOwnTextSharesNestedTexts takes the texts of nested ranges, as nested captures do: the blocks behind
// them stay within a constant times the longest, where a copy of each would grow with its square.
func TestOwnTextSharesNestedTexts(t *testing.T) {
	const n = 20_000
	p := &Parser{Input: NewControlledDocumentInput(strings.Repeat("x", n), input.Bytes, nil)}
	p.OwnValues()
	for i := 0; i < n/2-ownTextMax; i++ {
		p.Text(i, n-i)
	}
	total := 0
	for _, s := range p.own.blocks {
		total += len(s)
	}
	if total > 12*n {
		t.Errorf("the texts of nested ranges of %d bytes take %d bytes", n, total)
	}
}

// TestPiecesLetGoOfDeletedText inserts long strings into a text in pieces and deletes all but a character
// of each: the strings that the pieces refer to stay within a constant times the text.
func TestPiecesLetGoOfDeletedText(t *testing.T) {
	if !DocumentPieceInput {
		t.Skip("piece input is off in this build")
	}
	const paste = 10_000
	for _, unit := range []input.PositionUnit{input.Bytes, input.CodePoints} {
		d := NewDocumentPieces(strings.Repeat("ab", DocumentPieceMinSize), unit)
		for i := range 200 {
			at := 1 + (i*37)%(d.N-1)
			d.Replace(at, at, strings.Repeat("7", paste))
			d.Replace(at+1, at+paste, "")
			var sources []*pieceSource
			held, text := 0, 0
			for _, p := range d.Parts {
				text += len(p.Text)
				if !slices.Contains(sources, p.source) {
					sources = append(sources, p.source)
					held += p.source.size
				}
			}
			if held > 4*text {
				t.Fatalf("%v, paste %d: the pieces of a text of %d bytes refer to %d bytes", unit, i, text, held)
			}
		}
	}
}
