package libgo

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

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

// A walk of a run site moves the furthest end of the walks only if it has the hot span of characters, and
// a later walk turns the site hot only with that many characters below that end, however many bytes either
// has.
func TestRunWalksCompareCharacters(t *testing.T) {
	const size = len("日")
	in := strings.Repeat("日", 4*RunHotSpan)
	for _, c := range []struct {
		name  string
		walks [][2]int // the first and the last position of each walk
		hot   bool
	}{
		{"a short walk that ends past the others", [][2]int{{40, 40 + RunHotSpan - 1}, {10, 40 + RunHotSpan}}, false},
		{"a walk of the hot span that ends past the others", [][2]int{{40, 40 + RunHotSpan}, {10, 40 + RunHotSpan}}, true},
		{"a long walk over fewer characters than the hot span", [][2]int{{0, 2 * RunHotSpan}, {RunHotSpan + 1, 3 * RunHotSpan}}, false},
		{"a long walk over the hot span", [][2]int{{0, 2 * RunHotSpan}, {RunHotSpan, 3 * RunHotSpan}}, true},
	} {
		p := &Parser{Expectations: true}
		p.setSource(in, sxirinput.CodePoints)
		for _, w := range c.walks {
			p.Pos = w[1] * size
			p.RunWalked(0, w[0]*size)
		}
		if got := p.RunHot(0); got != c.hot {
			t.Errorf("%s: hot = %v, want %v", c.name, got, c.hot)
		}
	}
}

// The length of a walk that walkReaches takes from its bytes is the one that the positions of its ends
// give, for each pair of boundaries of the input, its end among them: in valid and in invalid UTF-8, where
// each byte that is part of no character counts as one, in both position units, in place and in the window
// of a stream. In place it leaves the index of the positions unbuilt.
func TestWalkReachesMatchesPositions(t *testing.T) {
	pieces := []string{"a", "é", "日", "😀", "\xff", "\x80", "\xe6\x97", "\xed\xa0\x80", "\xf0\x9f\x98"}
	rnd := rand.New(rand.NewSource(1))
	for _, set := range [][]string{pieces[:1], pieces[:2], {"日"}, {"😀"}, pieces[:4], {"\x80"}, {"a", "\x80"}, pieces} {
		var b strings.Builder
		for b.Len() < 6*RunHotSpan {
			b.WriteString(set[rnd.Intn(len(set))])
		}
		in := b.String()
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			parser := func() *Parser {
				p := &Parser{Expectations: true}
				p.setSource(in, unit)
				return p
			}
			stream := streamWindow(in, unit, true)
			var bounds []int
			for off := 0; off < len(in); {
				bounds = append(bounds, off)
				_, size := utf8.DecodeRuneInString(in[off:])
				off += size
			}
			bounds = append(bounds, len(in))
			at, p := parser(), parser()
			for i, start := range bounds {
				for _, end := range bounds[i:] {
					want := at.position(end) - at.position(start)
					if got := p.unitsIn(start, end); got != uint64(want) {
						t.Fatalf("%q in %v: unitsIn(%d, %d) = %d, the positions are %d apart", in, unit, start, end, got, want)
					}
					if got := p.walkReaches(start, end, RunHotSpan); got != (want >= RunHotSpan) {
						t.Fatalf("%q in %v: walkReaches of [%d, %d) = %v with %d units", in, unit, start, end, got, want)
					}
					if got := stream.walkReaches(start, end, RunHotSpan); got != (want >= RunHotSpan) {
						t.Fatalf("%q in %v: walkReaches of [%d, %d) in a stream = %v with %d units", in, unit, start, end, got, want)
					}
				}
			}
			if len(p.idx.counts) != 0 {
				t.Errorf("%q in %v: walkReaches built %d blocks of the position index", in, unit, len(p.idx.counts))
			}
		}
	}
}

// One other piece, a wider character or a byte that is none, decides whether a walk of ASCII of about the
// hot span in bytes is long: walkReaches is exact for the piece at each place of the walk.
func TestWalkReachesAroundTheSpan(t *testing.T) {
	for _, piece := range []string{"a", "é", "日", "😀", "\xff", "\x80", "\xe6\x97", "\x80\x80\x80\x80"} {
		for n := RunHotSpan - 1; n <= RunHotSpan+8; n++ {
			for at := 0; at+len(piece) <= n; at++ {
				walk := strings.Repeat("a", at) + piece + strings.Repeat("a", n-at-len(piece))
				for _, before := range []string{"", "é"} {
					in := before + walk
					p := &Parser{Expectations: true}
					p.setSource(in, sxirinput.CodePoints)
					stream := streamWindow(in, sxirinput.CodePoints, true)
					want := utf8.RuneCountInString(walk)
					for _, span := range []int{1, RunHotSpan - 4, RunHotSpan - 1, RunHotSpan, RunHotSpan + 1} {
						if got := p.walkReaches(len(before), len(in), span); got != (want >= span) {
							t.Fatalf("walkReaches of %q for %d = %v with %d characters", walk, span, got, want)
						}
						if got := stream.walkReaches(len(before), len(in), span); got != (want >= span) {
							t.Fatalf("walkReaches of %q in a stream for %d = %v with %d characters", walk, span, got, want)
						}
					}
					if len(p.idx.counts) != 0 {
						t.Fatalf("walkReaches of %q built the position index", walk)
					}
				}
			}
		}
	}
}

// runWalksModel turns hot as the specification of run sites says it, in positions: walks of fewer than span
// characters change nothing, and a walk is hot with span characters below the furthest end of the others.
type runWalksModel struct {
	end int
	hot bool
}

func (m *runWalksModel) walked(start, end, span int) {
	if end-start < span {
		return
	}
	m.hot = m.hot || min(end, m.end)-start >= span
	m.end = max(m.end, end)
}

// A run site turns hot at the walk at which the comparison of the positions of all its walks turns it hot,
// though RunWalked leaves the length of most walks open until a later walk goes back below their ends: for
// walks that mostly go forward, some of them back over few or over many of the walks before them, in valid
// and invalid UTF-8, in place and in a stream that discards the input before them.
func TestRunWalksMatchTheModel(t *testing.T) {
	pieces := []string{"a", "é", "日", "😀", "\xff", "\xe6\x97"}
	rnd := rand.New(rand.NewSource(1))
	var hots, colds, grown, discards int
	for round := range 4000 {
		set := [][]string{{"日"}, {"a", "日"}, pieces[:4], pieces}[round%4]
		var b strings.Builder
		for size := 1000 + rnd.Intn(20000); b.Len() < size; {
			b.WriteString(set[rnd.Intn(len(set))])
		}
		in := b.String()
		bounds := []int{0}
		for off := 0; off < len(in); {
			_, size := utf8.DecodeRuneInString(in[off:])
			off += size
			bounds = append(bounds, off)
		}
		unit := sxirinput.CodePoints
		if round%16 == 0 {
			unit = sxirinput.Bytes
		}
		position := func(i int) int {
			if unit == sxirinput.Bytes {
				return bounds[i]
			}
			return i
		}
		p := &Parser{Expectations: true}
		p.setSource(in, unit)
		stream := streamWindow(in, unit, true)
		stream.Expectations = true
		// The share of the walks of the hot span, and of those that go back.
		long, back := []int{0, 1, 10, 50}[rnd.Intn(4)], []int{0, 1, 5}[rnd.Intn(3)]
		var m runWalksModel
		floor := 0
		for at := 0; at < len(bounds)-1 && !m.hot; {
			start := at
			if rnd.Intn(100) < back {
				start = max(floor, at-rnd.Intn(8*RunHotSpan))
			}
			n := 12 + rnd.Intn(RunHotSpan-12)
			if rnd.Intn(100) < long {
				n = RunHotSpan + rnd.Intn(4*RunHotSpan)
			}
			if start < at && rnd.Intn(2) == 0 {
				n += at - start
			}
			end := min(start+n, len(bounds)-1)
			m.walked(position(start), position(end), RunHotSpan)
			for _, q := range []*Parser{p, stream} {
				q.Pos = bounds[end]
				if q.Pos-bounds[start] >= RunHotSpan { // as generated code
					q.RunWalked(0, bounds[start])
				}
				if got := q.RunHot(0); got != m.hot {
					t.Fatalf("round %d, stream %v, %v: hot = %v after the walk of [%d, %d), want %v", round, q.Stream != nil, unit, got, start, end, m.hot)
				}
			}
			at = max(at, end)
			if rnd.Intn(20) == 0 && at > floor+1 {
				floor += 1 + rnd.Intn(at-floor)
				base := stream.Stream.base
				stream.streamDiscard(bounds[floor] - 1)
				if stream.Stream.base != base {
					discards++
				}
			}
		}
		if m.hot {
			hots++
		} else {
			colds++
		}
		if len(p.runCold) > 0 && len(p.runCold[0].open) > 64 {
			grown++
		}
		if len(p.idx.counts) != 0 {
			t.Fatal("RunWalked built the position index")
		}
	}
	if hots < 500 || colds < 500 || grown < 100 || discards < 500 {
		t.Errorf("the walks do not cover the cases: %d sites hot and %d not, %d with more open walks than the first storage, %d discards", hots, colds, grown, discards)
	}
}

// A long walk whose length is open keeps its effect where the site stops keeping it open: when it is the
// last one that the storage holds, and when a stream discards the input at its start. The next walk begins
// in it, with the hot span of characters left of it or one fewer.
func TestOpenWalksKeepTheLongOne(t *testing.T) {
	const size, long = len("é"), RunHotSpan + 20
	for _, left := range []int{RunHotSpan - 1, RunHotSpan} {
		p := &Parser{Expectations: true}
		in := strings.Repeat("é", 100*RunHotSpan)
		p.setSource(in, sxirinput.CodePoints)
		at := 0
		walk := func(p *Parser, start, chars int) {
			p.Pos = (start + chars) * size
			p.RunWalked(0, start*size)
			at = start + chars
		}
		for range 63 {
			walk(p, at, RunHotSpan-1)
		}
		walk(p, at, long)
		if c := p.runCold[0]; c.n != 64 || len(c.open) != 64 {
			t.Fatalf("%d of the walks are open, with room for %d", c.n, len(c.open))
		}
		end := at
		walk(p, at, RunHotSpan-1)
		if c := p.runCold[0]; c.n != 1 {
			t.Fatalf("%d walks are open after the long one", c.n)
		}
		walk(p, end-left, left)
		if got := p.RunHot(0); got != (left >= RunHotSpan) {
			t.Errorf("a walk over %d characters of the last walk of a full storage: hot = %v", left, got)
		}

		stream := streamWindow(in[:4*RunHotSpan*size], sxirinput.CodePoints, true)
		stream.Expectations = true
		walk(stream, 2*RunHotSpan, long)
		stream.streamDiscard((2*RunHotSpan+long-left)*size - 1)
		if stream.Stream.base == 0 {
			t.Fatal("the stream discarded nothing")
		}
		walk(stream, 2*RunHotSpan+long-left, left)
		if got := stream.RunHot(0); got != (left >= RunHotSpan) {
			t.Errorf("a walk over %d characters of a walk whose start a stream discarded: hot = %v", left, got)
		}
	}
}

// A site whose walks go forward keeps one word for each walk whose length is open. Long walks among them
// keep the room as it was made, the memory limit counts the open walks, and the next parse starts with
// their storage and without them.
func TestOpenWalksStorage(t *testing.T) {
	walk := func(p *Parser, chars, walks int) {
		p.Expectations = true
		p.setSource(strings.Repeat("日", chars*walks), sxirinput.CodePoints)
		for i := range walks {
			p.Pos = (i + 1) * chars * len("日")
			p.RunWalked(0, i*chars*len("日"))
		}
	}
	var long, short Parser
	walk(&long, RunHotSpan, 1000)
	if got := len(long.runCold[0].open); got != 64 {
		t.Errorf("a site of long walks has room for %d open walks, want 64", got)
	}
	walk(&short, RunHotSpan-1, 1000)
	open := short.runCold[0].n
	if open < 900 || open > 1000 {
		t.Errorf("%d of 1000 short walks are open", open)
	}
	if got := short.openWalkBytes(); got != uint64(open)*8 {
		t.Errorf("the open walks count %d bytes, want %d", got, open*8)
	}
	held := short.heldBytes()
	short.runCold[0].n = 0
	if got := held - short.heldBytes(); got != uint64(open)*8 {
		t.Errorf("the memory limit counts %d bytes for the open walks, want %d", got, open*8)
	}
	b := newKeepBudget()
	next := Parser{runCold: keepRunCold(&b, long.runCold)}
	if c := next.runCold[0]; c.end != 0 || c.top != 0 || c.hot || c.n != 0 || len(c.open) != 0 || cap(c.open) != 64 {
		t.Errorf("the next parse starts with the state %+v", c)
	}
	b = keepBudget{}
	if keepRunCold(&b, long.runCold) != nil {
		t.Error("a state is kept beyond the budget")
	}
}

// The memory that a parse counts for its open walks is the same after each walk whatever storage an earlier
// parse left in the parser: for walks of which many are short, so that the room grows, and for long ones.
func TestOpenWalksCountIgnoresKeptStorage(t *testing.T) {
	run := func(p *Parser, in string, walks []int) []uint64 {
		p.Expectations = true
		p.setSource(in, sxirinput.CodePoints)
		var held []uint64
		at := 0
		for _, chars := range walks {
			p.Pos = at + chars*len("日")
			p.RunWalked(0, at)
			at = p.Pos
			held = append(held, p.openWalkBytes())
		}
		return held
	}
	in := strings.Repeat("日", 1000*(RunHotSpan+2))
	var grown Parser
	short := make([]int, 1000)
	for i := range short {
		short[i] = RunHotSpan - 1
	}
	run(&grown, in, short)
	kept := grown.runCold
	for _, every := range []int{1, 2, 3, 100, 1000} {
		walks := slices.Clone(short)
		for i := 0; i < len(walks); i += every {
			walks[i] = RunHotSpan + 1
		}
		b := newKeepBudget()
		kept = keepRunCold(&b, kept)
		if cap(kept[0].open) < 1000 {
			t.Fatalf("the kept storage has room for %d walks", cap(kept[0].open))
		}
		fresh, reused := Parser{}, Parser{runCold: kept}
		want, got := run(&fresh, in, walks), run(&reused, in, walks)
		if !slices.Equal(got, want) {
			t.Errorf("a long walk of each %d: a reused parser counts other bytes than a fresh one", every)
		}
	}
}
