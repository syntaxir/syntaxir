package libgo

import (
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestPositionBehindConversion checks the order in which a parse converts: the start of a node after
// the ends of its children, behind the conversion before, and then the next offset ahead. Every
// conversion is exact.
func TestPositionBehindConversion(t *testing.T) {
	// Records of ASCII after a non-ASCII byte, so that no conversion past the first is in the ASCII
	// prefix of the input.
	src := strings.Repeat("é{\"key\": 12345, \"v\": [1, 2, 3]}\n", 40)
	want := func(off int) int { return utf8.RuneCountInString(src[:off]) }
	p := &Parser{}
	p.setSource(src, sxirinput.CodePoints)
	rec := len("é{\"key\": 12345, \"v\": [1, 2, 3]}\n")
	for r := 1; r < 40; r++ {
		start := r*rec + len("é")
		ahead := start + 20
		next := ahead + 5
		if got := p.position(ahead); got != want(ahead) {
			t.Fatalf("position(%d) = %d, want %d", ahead, got, want(ahead))
		}
		// The start of the node, behind the conversion before.
		if got := p.position(start); got != want(start) {
			t.Fatalf("position(%d) = %d, want %d", start, got, want(start))
		}
		// The next conversion ahead.
		if got := p.position(next); got != want(next) {
			t.Fatalf("position(%d) = %d, want %d", next, got, want(next))
		}
	}
}

// TestStreamPositionBehindConversion is TestPositionBehindConversion for a stream window.
func TestStreamPositionBehindConversion(t *testing.T) {
	src := strings.Repeat("é{\"key\": 12345, \"v\": [1, 2, 3]}\n", 40)
	want := func(off int) int { return utf8.RuneCountInString(src[:off]) }
	p := streamWindow(src, sxirinput.CodePoints, true)
	rec := len("é{\"key\": 12345, \"v\": [1, 2, 3]}\n")
	for r := 1; r < 40; r++ {
		start := r*rec + len("é")
		ahead := start + 20
		next := ahead + 5
		if got := p.position(ahead); got != want(ahead) {
			t.Fatalf("position(%d) = %d, want %d", ahead, got, want(ahead))
		}
		if got := p.position(start); got != want(start) {
			t.Fatalf("position(%d) = %d, want %d", start, got, want(start))
		}
		if got := p.position(next); got != want(next) {
			t.Fatalf("position(%d) = %d, want %d", next, got, want(next))
		}
	}
}

// positionPieces are the pieces of random inputs: characters of every length, ill-formed bytes and
// truncated sequences, and runs of ASCII as long as a block.
var positionPieces = []string{"a", "bc", "é", "日", "𝄞", "\xff", "\x80", "\xe6\x97", "\xf0\x9d", "\n", "\xef\xbf\xbd",
	"\xe0\x80", "\xf4\x90\x80\x80", strings.Repeat("y", 30), strings.Repeat("z", posBlock)}

func positionText(rng *rand.Rand, pieces int) string {
	var b strings.Builder
	for range pieces {
		b.WriteString(positionPieces[rng.IntN(len(positionPieces))])
	}
	return b.String()
}

// TestPositionOrders checks the conversions of a parser of a string against decoding from the start, in
// orders near those of a parse: mostly at the frontier, some behind it and some past it. The blocks
// counted are those through the furthest conversion, and an observer's conversions do not change them.
func TestPositionOrders(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(5, 6))
	for round := range 400 {
		text := positionText(rng, rng.IntN(200))
		if round%8 == 0 {
			text = strings.Repeat("a", posBlock*rng.IntN(4))
		}
		offs := boundaries(text)
		p := &Parser{}
		p.setSource(text, sxirinput.CodePoints)
		blocks, k := 0, 0
		for range 300 {
			switch rng.IntN(8) {
			case 0:
				k = rng.IntN(len(offs))
			case 1:
				k = max(0, k-rng.IntN(20))
			default:
				k = min(len(offs)-1, k+rng.IntN(4))
			}
			off := offs[k]
			if rng.IntN(4) == 0 {
				if got := p.observedPosition(off); got != k {
					t.Fatalf("%q: observedPosition(%d) = %d, want %d", text, off, got, k)
				}
				if p.idx.counted != blocks {
					t.Fatalf("%q: %d blocks counted after an observer's conversion of %d, want %d", text, p.idx.counted, off, blocks)
				}
				continue
			}
			if off > 0 {
				blocks = max(blocks, off>>posBlockBits+1)
			}
			var got int
			switch rng.IntN(3) {
			case 0:
				got = p.position(off)
			case 1:
				got = int(p.At(off))
			default:
				got = k
				if back := p.offsetOf(k); back != off {
					t.Fatalf("%q: offsetOf(%d) = %d, want %d", text, k, back, off)
				}
			}
			if got != k {
				t.Fatalf("%q: the position of %d is %d, want %d", text, off, got, k)
			}
			if p.idx.counted != blocks {
				t.Fatalf("%q: %d blocks counted after the conversion of %d, want %d", text, p.idx.counted, off, blocks)
			}
		}
	}
}
