package engine

import (
	"math/rand"
	"testing"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// The pieces take byte positions in both units. Under the code-point unit an edit's positions are the
// boundaries of the flat text's characters, and its inserted text is normalized as the pieces
// normalize it, so the model follows the same rule as the Document.
func TestDocumentPiecesMatchFlatEdits(t *testing.T) {
	t.Parallel()
	insertions := []string{"", "a", "é", "日", "😀", "\n", "\xc3", "\xa9", "\xff", "\xe6\xbc"}
	for _, unit := range []input.PositionUnit{input.Bytes, input.CodePoints} {
		t.Run(unit.String(), func(t *testing.T) {
			const initial = "first\né日\xff\nlast"
			d := state.NewDocumentPieces(initial, unit)
			flat := initial
			if unit == input.CodePoints {
				flat = string([]rune(initial)) // the pieces normalize their text at each insertion
			}
			rng := rand.New(rand.NewSource(76))
			for edit := range 600 {
				// The boundaries of the flat text: every byte in Bytes, every character in CodePoints.
				bounds := []int{0}
				for i := 0; i < len(flat); {
					if unit == input.Bytes {
						i++
					} else {
						_, size := utf8.DecodeRuneInString(flat[i:])
						i += size
					}
					bounds = append(bounds, i)
				}
				start := bounds[rng.Intn(len(bounds))]
				end := start + rng.Intn(len(flat)-start+1)
				if unit == input.CodePoints {
					end = bounds[rng.Intn(len(bounds))]
					if end < start {
						start, end = end, start
					}
				}
				insert := insertions[rng.Intn(len(insertions))]
				if unit == input.CodePoints && !utf8.ValidString(insert) {
					insert = string([]rune(insert))
				}
				wantDelta := len(insert) - (end - start)
				flat = flat[:start] + insert + flat[end:]
				if got := d.Replace(start, end, insert); got != wantDelta {
					t.Fatalf("edit %d: delta %d, want %d", edit, got, wantDelta)
				}
				if got := d.Text(0, d.N); got != flat {
					t.Fatalf("edit %d: text %x, want %x", edit, got, flat)
				}
				if edit%17 == 0 {
					for pos := 0; pos < d.N; pos++ {
						got, ok := d.At(pos)
						if !ok || got != flat[pos] {
							t.Fatalf("edit %d position %d: %U, want %U", edit, pos, got, flat[pos])
						}
					}
					if d.N > 0 {
						a := rng.Intn(d.N)
						b := a + rng.Intn(d.N-a+1)
						if got := d.Text(a, b); got != flat[a:b] {
							t.Fatalf("edit %d range [%d,%d): %x, want %x", edit, a, b, got, flat[a:b])
						}
					}
				}
			}
		})
	}
}

// A piece slices its bytes in either unit. The large-offset case of the rune-indexed pieces no longer
// has a representation of its own: a piece's positions are the byte offsets of its text.
func TestDocumentPieceLargeByteOffsets(t *testing.T) {
	t.Parallel()
	p := state.DocumentPiece{Text: "éa"}
	if got := p.Sub(0, 2, input.CodePoints).Text; got != "é" {
		t.Fatalf("substring: %q", got)
	}
	sub := p.Sub(2, 3, input.CodePoints)
	if sub.Text != "a" {
		t.Fatalf("sliced piece: %q", sub.Text)
	}
}
