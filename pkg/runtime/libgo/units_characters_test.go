package libgo

import (
	"strings"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// MatchAnyLogical counts the character it advances over as one unit in code points, whatever its
// size, and as its bytes in Bytes. No generator prints a call of it, so no generated parser reaches it.
func TestMatchAnyLogicalCountsCharacters(t *testing.T) {
	for _, c := range []struct {
		unit  sxirinput.PositionUnit
		in    string
		units uint64
	}{
		{sxirinput.CodePoints, "a", 1},
		{sxirinput.CodePoints, "é", 1},
		{sxirinput.CodePoints, "😀", 1},
		{sxirinput.CodePoints, "\xff", 1},
		{sxirinput.Bytes, "é", 2},
	} {
		p := &Parser{Expectations: true}
		p.setSource(c.in, c.unit)
		if _, ok := p.MatchAnyLogical(false); !ok || p.Units != c.units {
			t.Errorf("%q in %v: MatchAnyLogical = %v with %d units, want true with %d", c.in, c.unit, ok, p.Units, c.units)
		}
	}
}

// A run site and a scan site turn hot when a walk walks the hot span of characters again, below the
// furthest end of the walks before it: in code points the span is counted in characters, so input of
// wider characters turns a site hot no sooner than ASCII does.
func TestWalksTurnHotInCharacters(t *testing.T) {
	in := strings.Repeat("日", 2*RunHotSpan)
	for _, c := range []struct {
		name string
		span int
		walk func(p *Parser, start int)
		hot  func(p *Parser) bool
	}{
		{"run site", RunHotSpan, func(p *Parser, start int) { p.RunWalked(0, start) }, func(p *Parser) bool { return p.RunHot(0) }},
		{"scan site", scanHotSpan, func(p *Parser, start int) { p.scanWalked(0, start) }, func(p *Parser) bool {
			return len(p.scanCold) > 0 && p.scanCold[0].hot
		}},
	} {
		// A walk shorter than the span leaves the site as it is, however many bytes it has: a later walk
		// below its end is not hot.
		if c.name == "run site" {
			p := &Parser{Expectations: true}
			p.setSource(in, sxirinput.CodePoints)
			p.Pos = (c.span + 1) * len("日")
			c.walk(p, 2*len("日"))
			c.walk(p, 0)
			if c.hot(p) {
				t.Errorf("%s: a walk of %d characters below the end of one of %d turns the site hot", c.name, c.span+1, c.span-1)
			}
		}
		for _, chars := range []int{c.span - 1, c.span} {
			p := &Parser{Expectations: true}
			p.setSource(in, sxirinput.CodePoints)
			end := chars * len("日")
			for range 2 {
				p.Pos = end
				c.walk(p, 0)
			}
			if got, want := c.hot(p), chars >= c.span; got != want {
				t.Errorf("%s: two walks of %d characters (%d bytes) of a hot span of %d: hot = %v, want %v", c.name, chars, end, c.span, got, want)
			}
		}
	}
}
