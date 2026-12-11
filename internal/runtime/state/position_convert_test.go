package state

import (
	"math/rand/v2"
	"strings"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
	"testing"
	"unicode/utf8"
)

// TestCharPositionsMatchTheDecoder checks positionOf at every character boundary, and at the end, against a
// count of the characters that utf8.DecodeRuneInString takes, on sources of ASCII, multi-byte characters
// and invalid bytes, longer than one block.
func TestCharPositionsMatchTheDecoder(t *testing.T) {
	pieces := []string{"a", "é", "日", "😀", "\xff", "\xe6\x97", "\x80", "́", "\xf0\x9f"}
	rng := rand.New(rand.NewPCG(1, 2))
	sources := []string{"", "abc", "日本語", "a\xffb", "éx"}
	for range 40 {
		var b strings.Builder
		for range 3 * valueimpl.PositionsStride {
			b.WriteString(pieces[rng.IntN(len(pieces))])
		}
		sources = append(sources, b.String())
	}
	for _, s := range sources {
		c := valueimpl.NewPositions(s)
		pos := 0
		for off := 0; ; {
			if got := c.PositionOf(off); got != pos {
				t.Fatalf("source %q: positionOf(%d) = %d, want %d", s, off, got, pos)
			}
			if off >= len(s) {
				break
			}
			_, size := utf8.DecodeRuneInString(s[off:])
			off += size
			pos++
		}
		if got := c.PositionOf(len(s) + 5); got != pos {
			t.Fatalf("source %q: positionOf past the end = %d, want %d", s, got, pos)
		}
	}
}
