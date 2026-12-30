package state

import (
	"math/rand"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// checkPieces checks the invariants of the pieces of d that bound the work of an edit and the text
// that pieces keep: none is empty, none is shorter than documentPieceMin unless it is the only one, and
// they follow each other without gaps.
func checkPieces(t *testing.T, d *documentPieces) {
	t.Helper()
	at := 0
	for i := range d.Parts {
		p := &d.Parts[i]
		n := p.length(d.unit)
		if p.start != at || n == 0 || n < documentPieceMin && len(d.Parts) > 1 {
			t.Fatalf("piece %d of %d: start %d, length %d, want start %d", i, len(d.Parts), p.start, n, at)
		}
		at += n
	}
	if at != d.N {
		t.Fatalf("the pieces hold %d positions of %d", at, d.N)
	}
}

// TestDocumentPiecesKeepTheirSizes runs random edits on a text of many pieces and compares it with a
// flat text, and the pieces with their invariants, after each.
func TestDocumentPiecesKeepTheirSizes(t *testing.T) {
	t.Parallel()
	for _, unit := range []input.PositionUnit{input.Bytes, input.CodePoints} {
		for seed := range int64(6) {
			rng := rand.New(rand.NewSource(seed))
			flat := []rune(strings.Repeat("aé日😀\n", 1+rng.Intn(20_000)))
			if unit == input.Bytes {
				flat = []rune(strings.Repeat("abcd\n", 1+rng.Intn(20_000)))
			}
			d := NewDocumentPieces(string(flat), unit)
			for step := range 1500 {
				start := rng.Intn(len(flat) + 1)
				end := start + min(rng.Intn(1+[]int{2, 300, 6000, 70_000}[rng.Intn(4)]), len(flat)-start)
				ins := []rune(strings.Repeat("x\n", rng.Intn(1+[]int{2, 300, 6000, 40_000}[rng.Intn(4)])))
				if got, want := d.Replace(start, end, string(ins)), len(ins)-(end-start); got != want {
					t.Fatalf("%v seed %d step %d: delta %d, want %d", unit, seed, step, got, want)
				}
				next := append([]rune(nil), flat[:start]...)
				flat = append(append(next, ins...), flat[end:]...)
				checkPieces(t, d)
				for range 20 {
					if len(flat) == 0 {
						break
					}
					pos := rng.Intn(len(flat))
					if r, ok := d.At(pos); !ok || r != flat[pos] {
						t.Fatalf("%v seed %d step %d: position %d is %q, want %q", unit, seed, step, pos, r, flat[pos])
					}
				}
				if step%50 == 0 {
					if got := d.Text(0, d.N); got != string(flat) {
						t.Fatalf("%v seed %d step %d: the text differs", unit, seed, step)
					}
				}
			}
		}
	}
}

// TestDocumentPiecesWorkOfAnEdit bounds the bytes that edits at random positions allocate: about the
// same for a text of 8 times the length. The control joins and decodes the whole text once in every 512
// pieces, as Replace did before, which grows with the text.
func TestDocumentPiecesWorkOfAnEdit(t *testing.T) {
	// The test reads the allocation counter of the process, so it does not run beside others.
	const edits = 2048
	work := func(n int, join bool) uint64 {
		rng := rand.New(rand.NewSource(1))
		d := NewDocumentPieces(strings.Repeat("abcdefg\n", n/8), input.CodePoints)
		for range 4 * n / documentPieceMin { // reach the pieces that edits everywhere leave
			start := rng.Intn(d.N)
			d.Replace(start, start+1, "x")
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for i := range edits {
			start := rng.Intn(d.N)
			d.Replace(start, start+1, "yz")
			if join && i%256 == 255 {
				d = NewDocumentPieces(d.Text(0, d.N), input.CodePoints)
			}
		}
		runtime.ReadMemStats(&after)
		return (after.TotalAlloc - before.TotalAlloc) / edits
	}
	small, large := work(1<<17, false), work(1<<20, false)
	if large > small+small/2 {
		t.Errorf("an edit allocates %d bytes in a text of %d positions and %d in one of %d", small, 1<<17, large, 1<<20)
	}
	if smallJoin, largeJoin := work(1<<17, true), work(1<<20, true); largeJoin < smallJoin+smallJoin/2 {
		t.Errorf("the control allocates %d bytes an edit, then %d at 8 times the length, want growth with the text", smallJoin, largeJoin)
	}
}
