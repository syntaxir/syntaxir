package libgo

import (
	"fmt"
	"strings"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestMatchLiteralLogicalInPlace checks that the in-place path of MatchLiteralLogical, which a parse
// that reads its whole input in place untracked takes for a literal without a value, ends where the
// general path ends, records the same expectation and counts the units that unitsIn counts over the
// match. The general path is the one of a parse that is not UntrackedInPlace: MatchLiteralOrdinary
// and unitsIn. The literals have characters of every UTF-8 size and U+FFFD, which the generator gives
// MatchLiteralReplacementLogical, but which the in-place path matches and counts alike; the inputs put
// the literal after ASCII, after wide characters and after an invalid byte, below and above the ASCII
// prefix of the offset index (posFast), in both position units.
func TestMatchLiteralLogicalInPlace(t *testing.T) {
	literals := []string{"a", ",", "\"\"", "\r\n", "é", "日本", "😀x", "a😀é日", "\ufeff", "\ufffd", "a\ufffdc"}
	prefixes := []string{"", "x", "ééé", "日", "\xff", "a\xffb", "😀"}
	for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
		for _, lit := range literals {
			rs := []rune(lit)
			for _, prefix := range prefixes {
				for _, rest := range []string{lit, lit + "z", lit[:len(lit)-1], lit[:len(lit)-1] + "z", "z" + lit, ""} {
					input := prefix + rest
					if input == "" {
						continue // an empty input is not read in place
					}
					t.Run(fmt.Sprintf("%d/%q/%q", unit, lit, input), func(t *testing.T) {
						var fast, general Parser
						for _, p := range []*Parser{&fast, &general} {
							p.setSource(input, unit)
							p.Pos = len(prefix)
							p.Units = 7
						}
						if !fast.UntrackedInPlace {
							t.Fatalf("the parse does not read its input in place untracked")
						}
						general.UntrackedInPlace = false
						_, fastOK := fast.MatchLiteralLogical(rs, lit, IdAny, false)
						_, generalOK := general.MatchLiteralLogical(rs, lit, IdAny, false)
						if fastOK != generalOK || fast.Pos != general.Pos || fast.Units != general.Units || fast.farthest != general.farthest {
							t.Fatalf("in place: ok=%t pos=%d units=%d farthest=%d; general: ok=%t pos=%d units=%d farthest=%d",
								fastOK, fast.Pos, fast.Units, fast.farthest, generalOK, general.Pos, general.Units, general.farthest)
						}
						if want := strings.HasPrefix(input[len(prefix):], lit); fastOK != want {
							t.Fatalf("matched %t, want %t", fastOK, want)
						}
						if !fastOK {
							if fast.Pos != len(prefix) || fast.Units != 7 || fast.farthest != len(prefix) {
								t.Fatalf("a miss moved to %d, counted %d units, or expected at %d", fast.Pos, fast.Units-7, fast.farthest)
							}
							return
						}
						if fast.Pos != len(prefix)+len(lit) {
							t.Fatalf("the match ends at %d, want %d", fast.Pos, len(prefix)+len(lit))
						}
						if want := uint64(7) + general.unitsIn(len(prefix), fast.Pos); fast.Units != want {
							t.Fatalf("in place counted %d units, unitsIn %d", fast.Units-7, want-7)
						}
					})
				}
			}
		}
	}
}
