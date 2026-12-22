package libgo

import (
	"maps"
	"slices"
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
		{"scan site", ScanHotSpan, func(p *Parser, start int) { p.ScanEnd(1, start, ScanHotSpan) }, func(p *Parser) bool { return p.RunHot(1) }},
	} {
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

// The crossings of a walk of a hot scan site after its first, at the end of its hot span, are at the
// stride positions, which are counted in the position unit of the parse: in code points a walk over
// wider characters crosses every scanStride characters, at the offsets of those characters, whatever
// the offset of its start.
func TestStrideCrossingsInCharacters(t *testing.T) {
	const chars, width = 100, len("日")
	p := &Parser{Expectations: true}
	p.setSource(strings.Repeat("日", chars), sxirinput.CodePoints)
	for range 2 {
		p.Pos = chars * width
		p.ScanEnd(1, 0, ScanHotSpan)
	}
	if !p.RunHot(1) {
		t.Fatal("the site is not hot after two walks")
	}
	start := width
	p.Pos = start
	count, due := 0, p.Pos+ScanHotSpan
	for p.Pos < chars*width {
		p.Pos += width
		count++
		if p.Pos >= due {
			count, due = p.ScanReach(1, start, count)
		}
	}
	p.ScanEnd(1, start, count)
	// The first crossing is the position after the characters of the hot span, the character 17.
	want := []int{(1 + ScanHotSpan) * width}
	for q := 2 * scanStride; q < chars; q += scanStride {
		want = append(want, q*width)
	}
	if got := slices.Sorted(maps.Keys(p.strideTable(1))); !slices.Equal(got, want) {
		t.Errorf("the walk from the second character recorded its crossings at the offsets %v, want %v", got, want)
	}
}
