package libgo

import (
	"math"
	"math/rand"
	"testing"
	"unicode/utf8"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// naiveLineCol returns the line and column of the offset off of text, a character boundary or past
// the end, by a scan from the start, the column in the unit.
func naiveLineCol(text string, off int, unit sxirinput.PositionUnit) (int, int) {
	line, col := 1, 1
	for i := 0; i < min(off, len(text)); {
		size := 1
		if unit == sxirinput.CodePoints {
			_, size = utf8.DecodeRuneInString(text[i:])
		}
		if text[i] == '\n' {
			line, col = line+1, 1
		} else {
			col++ // one unit: a character in code points, a byte in Bytes
		}
		i += size
	}
	return line, col
}

// streamWindow returns a parser of a stream in unit whose window holds text, all of the stream so
// far, as streamRead leaves it.
func streamWindow(text string, unit sxirinput.PositionUnit, eof bool) *Parser {
	p := &Parser{unit: unit, Stream: &streamInput{baseLine: 1, baseCol: 1, eof: eof}, posFast: math.MaxInt}
	s := p.Stream
	s.bs = []byte(text)
	for s.ascii < len(text) && text[s.ascii] < utf8.RuneSelf {
		s.ascii++
	}
	if unit == sxirinput.CodePoints {
		p.posFast = s.ascii
	}
	return p
}

// TestStreamLineColMatchesScan checks streamLineCol of a stream window against a scan from the
// start of the input, for queries in any order, offsets beyond the loaded end and discards at commit
// points between them, on input with multi-byte characters and invalid bytes.
func TestStreamLineColMatchesScan(t *testing.T) {
	t.Parallel()
	pieces := []string{"a", "b", "\n", "é", "日", "\xff", "𝄞"}
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		rng := rand.New(rand.NewSource(1))
		for round := 0; round < 200; round++ {
			var text string
			var bounds []int
			for range 1 + rng.Intn(300) {
				bounds = append(bounds, len(text))
				text += pieces[rng.Intn(len(pieces))]
			}
			bounds = append(bounds, len(text))
			eof := round%5 == 0
			p := streamWindow(text, unit, eof)
			s := p.Stream
			for q := 0; q < 100; q++ {
				if rng.Intn(8) == 0 {
					// A commit point at a boundary after the window's base discards the input before
					// the unit before it, also once the stream has ended, when the first lines come from
					// the table of the whole input.
					var later []int
					for _, b := range bounds {
						if b > s.base+1 {
							later = append(later, b)
						}
					}
					if len(later) > 0 {
						p.streamDiscard(later[rng.Intn(len(later))] - 1)
					}
				}
				off := bounds[rng.Intn(len(bounds))]
				if rng.Intn(10) == 0 {
					off = len(text) + rng.Intn(20)
				}
				line, col := p.streamLineCol(off)
				wl, wc := naiveLineCol(text, max(off, s.lineRef), unit)
				if line != wl || col != wc {
					t.Fatalf("unit %v round %d: streamLineCol(%d) with line reference %d = %d:%d, want %d:%d", unit, round, off, s.lineRef, line, col, wl, wc)
				}
			}
		}
	}
}

// TestStreamPositionMatchesScan checks the conversions of a stream in code points against decoding
// from the start, in any order and across discards at commit points, and the text of ranges.
func TestStreamPositionMatchesScan(t *testing.T) {
	t.Parallel()
	pieces := []string{"a", "bc", "é", "日", "𝄞", "\xff", "\x80", "\xe6\x97", "\n", "\xef\xbf\xbd", "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"}
	rng := rand.New(rand.NewSource(2))
	for round := 0; round < 200; round++ {
		var b []byte
		for range rng.Intn(400) {
			b = append(b, pieces[rng.Intn(len(pieces))]...)
		}
		text := string(b)
		offs := boundaries(text)
		p := streamWindow(text, sxirinput.CodePoints, true)
		s := p.Stream
		floor := 0
		for q := 0; q < 200; q++ {
			if rng.Intn(16) == 0 {
				var later []int
				for _, o := range offs {
					if o > s.base+1 {
						later = append(later, o)
					}
				}
				if len(later) > 0 {
					p.streamDiscard(later[rng.Intn(len(later))] - 1)
					if s.lineRef > floor {
						floor = s.lineRef
					}
				}
			}
			k := rng.Intn(len(offs))
			for offs[k] < floor {
				k = rng.Intn(len(offs))
			}
			if got := p.position(offs[k]); got != k {
				t.Fatalf("round %d: position(%d) = %d, want %d", round, offs[k], got, k)
			}
			if got := p.offsetOf(k); got != offs[k] {
				t.Fatalf("round %d: offsetOf(%d) = %d, want %d", round, k, got, offs[k])
			}
			j := k + rng.Intn(len(offs)-k)
			want := ""
			for _, r := range text[offs[k]:offs[j]] {
				want += string(r)
			}
			if got := p.Text(offs[k], offs[j]); got != want {
				t.Fatalf("round %d: Text(%d, %d) = %q, want %q", round, offs[k], offs[j], got, want)
			}
		}
	}
}
