package libgo

import (
	"reflect"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestClassHas builds the tables the way the generator does for [a-c_ à-ÿ] and its negation and
// compares membership with the definition.
func TestClassHas(t *testing.T) {
	member := func(r rune) bool {
		return r == 'a' || r == 'b' || r == 'c' || r == '_' || r >= 0xe0 && r <= 0xff
	}
	for _, neg := range []bool{false, true} {
		c := Class{Wide: []rune{0xe0, 0xff}, Neg: neg}
		for r := rune(0); r < 128; r++ {
			if member(r) != neg {
				c.ASCII[r>>6] |= 1 << (uint(r) & 63)
			}
		}
		for r := rune(0); r < 0x300; r++ {
			if got, want := c.Has(r), member(r) != neg; got != want {
				t.Fatalf("neg=%v Has(%U) = %v, want %v", neg, r, got, want)
			}
		}
	}
}

// TestClassSkip runs ClassSkip and ClassesSkip over code-point and byte inputs, with multi-byte,
// invalid UTF-8 and end-of-input cases, and checks the offset and the recorded expectation.
func TestClassSkip(t *testing.T) {
	letters := &Class{Wide: []rune{0xe0, 0xff}}
	for _, r := range "az?" {
		letters.ASCII[r>>6] |= 1 << (uint(r) & 63)
	}
	notQ := &Class{Neg: true}
	for r := 0; r < 128; r++ {
		if r != 'q' {
			notQ.ASCII[r>>6] |= 1 << (uint(r) & 63)
		}
	}
	parser := func(unit sxirinput.PositionUnit, in string, pos int) *TParser {
		p := &TParser{Parser: &Parser{unit: unit, Expectations: true}}
		p.setSource(in, unit)
		p.Pos = pos
		return p
	}
	for _, tc := range []struct {
		name    string
		unit    sxirinput.PositionUnit
		in      string
		pos     int
		c       *Class
		ok      bool
		wantPos int
	}{
		{"ascii rune", sxirinput.CodePoints, "xa", 1, letters, true, 2},
		{"bit 63", sxirinput.CodePoints, "?", 0, letters, true, 1},
		{"bit 64 miss", sxirinput.CodePoints, "@", 0, letters, false, 0},
		{"bit 127 miss", sxirinput.CodePoints, "\x7f", 0, letters, false, 0},
		{"wide rune", sxirinput.CodePoints, "é", 0, letters, true, 2},
		{"invalid rune miss", sxirinput.CodePoints, "\xff", 0, letters, false, 0},
		{"invalid rune negated", sxirinput.CodePoints, "\xffa", 0, notQ, true, 1},
		{"wide miss", sxirinput.CodePoints, "ā", 0, letters, false, 0},
		{"end rune", sxirinput.CodePoints, "a", 1, letters, false, 1},
		{"ascii byte", sxirinput.Bytes, "xz", 1, letters, true, 2},
		{"ascii byte miss", sxirinput.Bytes, "b", 0, letters, false, 0},
		{"wide byte", sxirinput.Bytes, "é", 0, letters, true, 2},
		{"invalid byte", sxirinput.Bytes, "\xff", 0, letters, false, 0},
		{"invalid byte negated", sxirinput.Bytes, "\xff", 0, notQ, true, 1},
		{"negated wide", sxirinput.Bytes, "ā", 0, notQ, true, 2},
		{"negated miss", sxirinput.CodePoints, "q", 0, notQ, false, 0},
		{"end byte", sxirinput.Bytes, "a", 1, letters, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := parser(tc.unit, tc.in, tc.pos)
			if got := p.ClassSkip(tc.c, 7); got != tc.ok || p.Pos != tc.wantPos {
				t.Fatalf("ClassSkip = %v at %d, want %v at %d", got, p.Pos, tc.ok, tc.wantPos)
			}
			wantExp := []ExpID(nil)
			if !tc.ok {
				wantExp = []ExpID{7}
			}
			if len(p.exp) != len(wantExp) || len(wantExp) == 1 && (p.exp[0] != 7 || p.farthest != tc.pos) {
				t.Fatalf("expectations %v at %d, want %v at %d", p.exp, p.farthest, wantExp, tc.pos)
			}
		})
	}
	steps := []ClassStep{{letters, 1}, {notQ, 2}, {letters, 3}}
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		p := parser(unit, "aéz", 0)
		if !p.ClassesSkip(steps) || p.Pos != p.n {
			t.Fatalf("unit %v: ClassesSkip(aéz) stopped at %d", unit, p.Pos)
		}
		p = parser(unit, "aqz", 0)
		if p.ClassesSkip(steps) || p.Pos != 1 || len(p.exp) != 1 || p.exp[0] != 2 || p.farthest != 1 {
			t.Fatalf("unit %v: ClassesSkip(aqz) = pos %d, expectations %v at %d; want the second step at 1", unit, p.Pos, p.exp, p.farthest)
		}
	}
}

// TestClassesMatch compares the forms of ClassesMatch with the reads, cells and appends that a generated
// parser prints for the classes one by one: the position, the expectation, the units and the cells, on a
// match and on a miss at each step, over inputs of one and more bytes a character.
func TestClassesMatch(t *testing.T) {
	word := &Class{Wide: []rune{0xe0, 0xff}}
	for _, r := range "abcxyz" {
		word.ASCII[r>>6] |= 1 << (uint(r) & 63)
	}
	steps := []ClassStep{{word, 1}, {word, 2}, {word, 3}}
	type result struct {
		ok            bool
		pos, farthest int
		exp           []ExpID
		units         uint64
		kids          []any
	}
	forms := []struct {
		name string
		run  func(p *TParser, kids []any) ([]any, bool)
		cell func(p *TParser, start int) any
		// counts reports that the form counts the input it advances over.
		counts bool
	}{
		{"ClassesMatch", func(p *TParser, kids []any) ([]any, bool) { return p.ClassesMatch(steps, kids) },
			func(p *TParser, start int) any { return p.NewMatchOrdinary(start, p.Pos, p.Text(start, p.Pos), true) }, false},
		{"ClassesMatchV", func(p *TParser, kids []any) ([]any, bool) { return p.ClassesMatchV(steps, kids) },
			func(p *TParser, start int) any { return p.NewMatchOrdinaryV(start, p.Pos, p.Text(start, p.Pos), true) }, false},
		{"ClassesMatchLogical", func(p *TParser, kids []any) ([]any, bool) { return p.ClassesMatchLogical(steps, kids) },
			func(p *TParser, start int) any { return p.NewMatch(start, p.Pos, p.Text(start, p.Pos), true) }, true},
		{"ClassesMatchLogicalV", func(p *TParser, kids []any) ([]any, bool) { return p.ClassesMatchLogicalV(steps, kids) },
			func(p *TParser, start int) any { return p.NewMatchV(start, p.Pos, p.Text(start, p.Pos), true) }, true},
	}
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		for _, in := range []string{"abc", "aéz", "éüà", "aé", "a", "", "?bc", "a?c", "éü?", "a\xffc", "abcd"} {
			parser := func() *TParser {
				p := &TParser{Parser: &Parser{unit: unit, Expectations: true}}
				p.setSource(in, unit)
				return p
			}
			for _, f := range forms {
				first := "first"
				got := parser()
				kids, ok := f.run(got, []any{first})
				g := result{ok, got.Pos, got.farthest, got.exp, got.Units, kids}

				want := parser()
				w := result{ok: true, kids: []any{first}}
				for _, s := range steps {
					start := want.Pos
					ch, size, more := want.PeekOrdinary()
					if !more || !s.C.Has(ch) {
						want.Expect(want.Pos, s.ID)
						w.ok = false
						break
					}
					want.Pos += size
					if f.counts {
						want.Units += want.unitsIn(start, want.Pos)
					}
					w.kids = append(w.kids, f.cell(want, start))
				}
				w.pos, w.farthest, w.exp, w.units = want.Pos, want.farthest, want.exp, want.Units
				if !reflect.DeepEqual(g, w) {
					t.Errorf("unit %v, %q: %s = %+v, want %+v", unit, in, f.name, g, w)
				}
			}
		}
	}
}

// TestLookClass checks the lookahead of a class: it reports what the class does at the position, leaves
// the position, the silent depth and the expectations as they were, and counts the units of a character
// that matched in the form that counts.
func TestLookClass(t *testing.T) {
	c := &Class{Wide: []rune{0xe0, 0xff}}
	c.ASCII['a'>>6] |= 1 << ('a' & 63)
	for _, tc := range []struct {
		unit  sxirinput.PositionUnit
		in    string
		pos   int
		ok    bool
		units uint64
	}{
		{sxirinput.CodePoints, "xa", 1, true, 1}, {sxirinput.CodePoints, "xa", 0, false, 0},
		{sxirinput.CodePoints, "é", 0, true, 1}, {sxirinput.Bytes, "é", 0, true, 2},
		{sxirinput.Bytes, "ā", 0, false, 0}, {sxirinput.CodePoints, "a", 1, false, 0},
		{sxirinput.CodePoints, "\xff", 0, false, 0},
	} {
		for _, logical := range []bool{false, true} {
			p := &TParser{Parser: &Parser{unit: tc.unit, Expectations: true}}
			p.setSource(tc.in, tc.unit)
			p.Pos = tc.pos
			look, units := p.LookClass, uint64(0)
			if logical {
				look, units = p.LookClassLogical, tc.units
			}
			if got := look(c, 1); got != tc.ok || p.Pos != tc.pos || p.Silent != 0 || len(p.exp) != 0 || p.Units != units {
				t.Errorf("%q at %d, unit %v, logical %v: %v at %d, silent %d, expectations %v, %d units; want %v at %d and %d units",
					tc.in, tc.pos, tc.unit, logical, got, p.Pos, p.Silent, p.exp, p.Units, tc.ok, tc.pos, units)
			}
		}
	}
}
