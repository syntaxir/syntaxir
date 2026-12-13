package libgo

import (
	"fmt"
	"slices"
	"testing"
	"unicode/utf8"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// BenchmarkLiteralMatcher excludes generated rule calls, input setup and tree
// construction, and includes ordinary mismatches as well as valid successes.
func BenchmarkLiteralMatcher(b *testing.B) {
	for _, text := range []string{"keyword", "日本語", "�", "é�x"} {
		rs := []rune(text)
		matcher := (*Parser).MatchLiteral
		if slices.Contains(rs, utf8.RuneError) {
			matcher = (*Parser).MatchLiteralReplacement
		}
		for _, match := range []bool{true, false} {
			input := text
			if !match {
				chars := []rune(text)
				chars[len(chars)-1] = '!'
				input = string(chars)
			}
			for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
				b.Run(fmt.Sprintf("%x/%t/%d", text, match, unit), func(b *testing.B) {
					p := Parser{Silent: 1}
					p.setSource(input, unit)
					b.ReportAllocs()
					for b.Loop() {
						p.Pos = 0
						if _, ok := matcher(&p, rs, text, 0, false); ok != match {
							b.Fatalf("match=%v want %v", ok, match)
						}
					}
				})
			}
		}
	}
}

// TestLiteralMatcherForms checks the two forms of the literal matchers, which the generator selects
// by whether the literal has U+FFFD. The form of a literal without it matches the text of the
// literal and fails anywhere else; the form of a literal with it also matches an invalid byte of the
// input for that character, in bytes, where the text and the size are those of the input. A
// literal that fails leaves the position where it was and records its expectation there.
func TestLiteralMatcherForms(t *testing.T) {
	type matcher func(p *Parser, rs []rune, text string, desc ExpID, build bool) (*valueimpl.Node, bool)
	plain := map[string]matcher{
		"MatchLiteral":         (*Parser).MatchLiteral,
		"MatchLiteralOrdinary": (*Parser).MatchLiteralOrdinary,
		"MatchLiteralTraced":   (*Parser).MatchLiteralTraced,
		"MatchLiteralLogical":  (*Parser).MatchLiteralLogical,
	}
	replacement := map[string]matcher{
		"MatchLiteralReplacement":         (*Parser).MatchLiteralReplacement,
		"MatchLiteralReplacementOrdinary": (*Parser).MatchLiteralReplacementOrdinary,
		"MatchLiteralReplacementTraced":   (*Parser).MatchLiteralReplacementTraced,
		"MatchLiteralReplacementLogical":  (*Parser).MatchLiteralReplacementLogical,
	}
	cases := []struct {
		name    string
		forms   map[string]matcher
		literal string
		input   string
		unit    sxirinput.PositionUnit
		// end is the position after the match, or -1 for a literal that fails.
		end  int
		text string
	}{
		{"no U+FFFD, matches", plain, "abc", "xabc", sxirinput.Bytes, 4, "abc"},
		{"no U+FFFD, matches", plain, "abc", "xabc", sxirinput.CodePoints, 4, "abc"},
		{"no U+FFFD, differs", plain, "abc", "xabd", sxirinput.Bytes, -1, ""},
		{"no U+FFFD, differs", plain, "abc", "xabd", sxirinput.CodePoints, -1, ""},
		{"no U+FFFD, invalid byte", plain, "abc", "xa\xffc", sxirinput.Bytes, -1, ""},
		{"no U+FFFD, input ends", plain, "abc", "xab", sxirinput.Bytes, -1, ""},
		{"U+FFFD, its encoding", replacement, "a\ufffdc", "xa\ufffdc", sxirinput.Bytes, 6, "a\ufffdc"},
		{"U+FFFD, its encoding", replacement, "a\ufffdc", "xa\ufffdc", sxirinput.CodePoints, 6, "a\ufffdc"},
		{"U+FFFD, invalid byte", replacement, "a\ufffdc", "xa\xffc", sxirinput.Bytes, 4, "a\xffc"},
		{"U+FFFD, differs", replacement, "a\ufffdc", "xa\xffd", sxirinput.Bytes, -1, ""},
		{"U+FFFD, differs", replacement, "a\ufffdc", "xa\ufffdd", sxirinput.CodePoints, -1, ""},
		{"U+FFFD, input ends", replacement, "a\ufffdc", "xa\xff", sxirinput.Bytes, -1, ""},
	}
	for _, c := range cases {
		for name, match := range c.forms {
			t.Run(fmt.Sprintf("%s/unit %d/%s", c.name, c.unit, name), func(t *testing.T) {
				var p Parser
				p.setSource(c.input, c.unit)
				p.Pos = 1
				_, ok := match(&p, []rune(c.literal), c.literal, IdAny, false)
				if c.end < 0 {
					if ok || p.Pos != 1 {
						t.Fatalf("the literal matched (%t) or moved the position to %d", ok, p.Pos)
					}
					if p.farthest != 1 {
						t.Fatalf("the expectation is recorded at %d, not at the start of the literal", p.farthest)
					}
					return
				}
				if !ok || p.Pos != c.end {
					t.Fatalf("ok=%t and the position is %d, want a match that ends at %d", ok, p.Pos, c.end)
				}
				if got := p.LiteralText(1, c.literal); got != c.text {
					t.Fatalf("the text of the match is %q, want %q", got, c.text)
				}
			})
		}
	}
}
