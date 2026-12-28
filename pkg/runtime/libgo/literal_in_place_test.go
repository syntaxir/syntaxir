package libgo

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestLiteralMatchesInPlace checks that the in-place path of MatchLiteralLogical and MatchLiteral, which
// a parse that reads its whole input in place untracked takes for a literal without a value, ends where
// the general path ends, records the same expectations and, for MatchLiteralLogical, counts the units
// that the count of the input gives over the match. The general path is the one of the same parse with
// UntrackedInPlace off: MatchLiteralOrdinary and the count of the input, or the stream and Document
// tests of MatchLiteral. Both are also held to the literal's prefix test. The literals have characters
// of every UTF-8 size and U+FFFD, which the generator gives the matches of their own but which the
// in-place path matches and counts alike; the inputs put the literal after ASCII, after wide characters
// and after an invalid byte, below and above the ASCII prefix of the offset index, in both position
// units.
func TestLiteralMatchesInPlace(t *testing.T) {
	type match func(p *Parser, rs []rune, text string, desc ExpID, build bool) (*valueimpl.Node, bool)
	// skip is a match without the value as a generated parser calls it: a literal of one byte first
	// through the test of the byte.
	skip := func(char func(*Parser, byte) bool, lit func(*Parser, []rune, string, ExpID) bool) match {
		return func(p *Parser, rs []rune, text string, desc ExpID, _ bool) (*valueimpl.Node, bool) {
			return nil, len(text) == 1 && char(p, text[0]) || lit(p, rs, text, desc)
		}
	}
	matches := []struct {
		name   string
		match  match
		counts bool
	}{{"MatchLiteralLogical", (*Parser).MatchLiteralLogical, true}, {"MatchLiteral", (*Parser).MatchLiteral, false},
		{"SkipLiteralLogical", skip((*Parser).SkipByteLogical, (*Parser).SkipLiteralLogical), true},
		{"SkipLiteral", skip((*Parser).SkipByte, (*Parser).SkipLiteral), false}}
	literals := []string{"a", ",", "\"\"", "\r\n", "é", "日本", "😀x", "a😀é日", "\ufeff", "\ufffd", "a\ufffdc"}
	prefixes := []string{"", "x", "ééé", "日", "\xff", "a\xffb", "😀"}
	for _, m := range matches {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
			for _, lit := range literals {
				for _, prefix := range prefixes {
					for _, rest := range []string{lit, lit + "z", lit[:len(lit)-1], lit[:len(lit)-1] + "z", "z" + lit, ""} {
						input := prefix + rest
						if input == "" {
							continue // an empty input is not read in place
						}
						t.Run(fmt.Sprintf("%s/%d/%q/%q", m.name, unit, lit, input), func(t *testing.T) {
							checkLiteralInPlace(t, m.match, m.counts, unit, lit, prefix, input)
						})
					}
				}
			}
		}
	}
}

func checkLiteralInPlace(t *testing.T, match func(*Parser, []rune, string, ExpID, bool) (*valueimpl.Node, bool), counts bool, unit sxirinput.PositionUnit, lit, prefix, input string) {
	t.Helper()
	var fast, general Parser
	for _, p := range []*Parser{&fast, &general} {
		p.setSource(input, unit)
		p.Pos = len(prefix)
		p.Units = 7
		p.Expectations = true        // the parse records the set of expectations, which a miss joins
		p.Expect(len(prefix), IdAny) // an expectation at the position
	}
	if !fast.UntrackedInPlace {
		t.Fatalf("the parse does not read its input in place untracked")
	}
	general.UntrackedInPlace = false
	const desc = ExpID(3)
	_, ok := match(&fast, []rune(lit), lit, desc, false)
	_, generalOK := match(&general, []rune(lit), lit, desc, false)
	if ok != generalOK || fast.Pos != general.Pos || fast.Units != general.Units || fast.farthest != general.farthest ||
		!slices.Equal(fast.exp, general.exp) || fast.expBits != general.expBits {
		t.Fatalf("in place: ok=%t pos=%d units=%d farthest=%d expected=%v/%x; general: ok=%t pos=%d units=%d farthest=%d expected=%v/%x",
			ok, fast.Pos, fast.Units, fast.farthest, fast.exp, fast.expBits,
			generalOK, general.Pos, general.Units, general.farthest, general.exp, general.expBits)
	}
	if want := strings.HasPrefix(input[len(prefix):], lit); ok != want {
		t.Fatalf("matched %t, want %t", ok, want)
	}
	if !ok {
		if fast.Pos != len(prefix) || fast.Units != 7 || fast.farthest != len(prefix) || !slices.Contains(fast.exp, desc) {
			t.Fatalf("a miss moved to %d, counted %d units, or did not expect %d at %d: %v", fast.Pos, fast.Units-7, desc, fast.farthest, fast.exp)
		}
		return
	}
	if fast.Pos != len(prefix)+len(lit) {
		t.Fatalf("the match ends at %d, want %d", fast.Pos, len(prefix)+len(lit))
	}
	want := uint64(7)
	if counts {
		want += general.unitsIn(len(prefix), fast.Pos)
	}
	if fast.Units != want {
		t.Fatalf("in place counted %d units, want %d", fast.Units-7, want-7)
	}
}
