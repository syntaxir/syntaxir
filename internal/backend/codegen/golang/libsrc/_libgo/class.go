package libgo

import "math"

// Class is a character class for generated parsers; not a stable API. ASCII is the bitset of the
// characters below 128 that the class matches, Wide the inclusive [lo, hi] pairs of the members at
// or above 128, and Neg inverts the membership of the characters at or above 128 (the bitset
// already accounts for it below).
type Class struct {
	ASCII [2]uint64
	Wide  []rune
	Neg   bool
}

// Has reports whether r belongs to the class.
func (c *Class) Has(r rune) bool {
	if uint32(r) < 128 {
		return c.ASCII[r>>6]>>(uint(r)&63)&1 != 0
	}
	return c.hasWide(r)
}

func (c *Class) hasWide(r rune) bool {
	for i := 0; i+1 < len(c.Wide); i += 2 {
		if r >= c.Wide[i] && r <= c.Wide[i+1] {
			return !c.Neg
		}
	}
	return c.Neg
}

// ClassFast consumes one ASCII character of c and reports whether it did. It changes nothing
// otherwise, and the caller then runs ClassSkip for the other characters and the expectation. It
// is small enough for the compiler to inline into the generated parser.
func (p *TParser) ClassFast(c *Class) bool {
	i := p.Pos
	r := uint32(128)
	if i < len(p.Src) {
		r = uint32(p.Src[i])
	}
	if r < 128 && c.ASCII[r>>6]>>(r&63)&1 != 0 {
		p.Pos = i + 1
		return true
	}
	return false
}

// ClassSkip consumes one character of c in an ordinary parse and reports whether there was one;
// otherwise it records the expectation id at the position.
func (p *TParser) ClassSkip(c *Class, id ExpID) bool {
	if p.ClassFast(c) {
		return true
	}
	return p.classSkip(c, id)
}

func (p *TParser) classSkip(c *Class, id ExpID) bool {
	if p.Stream == nil && p.Pos < p.n {
		if b := uint32(p.Src[p.Pos]); b < 128 {
			if c.ASCII[b>>6]>>(b&63)&1 != 0 {
				p.Pos++
				return true
			}
			p.Expect(p.Pos, id)
			return false
		}
	}
	ch, size, ok := p.PeekOrdinary()
	if !ok || !c.Has(ch) {
		p.Expect(p.Pos, id)
		return false
	}
	p.Pos += size
	return true
}

// ClassAhead reports whether the next character is an ASCII character of c, read in place. It is small
// enough for the compiler to inline into the generated parser, which calls ClassRun or SiteRun where
// it holds.
//
// ClassAhead is for generated parsers; not a stable API.
func (p *Parser) ClassAhead(c *Class) bool {
	r := uint32(128)
	if i := uint(p.Pos); i < uint(len(p.Src)) {
		r = uint32(p.Src[i])
	}
	return r < 128 && c.ASCII[r>>6]>>(r&63)&1 != 0
}

// ClassRun advances over the ASCII characters of c at the position, as the iterations of a scan loop
// that counts a unit for each character do, and returns their number. An iteration checks the
// counter first (UnitsCheck), so the run ends before the iteration that would call PollUnits, which
// the loop itself then makes.
//
// ClassRun is for generated parsers; not a stable API.
func (p *Parser) ClassRun(c *Class) int { return p.classRun(c, math.MaxInt) }

// SiteRun is ClassRun for a walk of a scan site that has matched count characters: a walk below the
// hot span stops at it, where the loop looks for the record of the walk (ScanReach).
//
// SiteRun is for generated parsers; not a stable API.
func (p *Parser) SiteRun(c *Class, count int) int {
	if count < scanHotSpan {
		return p.classRun(c, scanHotSpan-count)
	}
	return p.classRun(c, math.MaxInt)
}

// classRun is ClassRun over at most limit characters.
func (p *Parser) classRun(c *Class, limit int) int {
	if p.Units >= p.UnitsCheck || p.Pos >= len(p.Src) {
		return 0
	}
	run := p.Src[p.Pos:]
	if room := p.UnitsCheck - p.Units; uint64(limit) > room {
		limit = int(room)
	}
	if limit < len(run) {
		run = run[:limit]
	}
	low, high := c.ASCII[0], c.ASCII[1]
	n := 0
	for ; n < len(run); n++ {
		b := run[n]
		set := low
		if b >= 64 {
			set = high
		}
		if b >= 128 || set>>(b&63)&1 == 0 {
			break
		}
	}
	p.Pos += n
	p.Units += uint64(n)
	return n
}

// ClassStep is one character class of a sequence, with the expectation to record when it fails.
//
// ClassStep is for generated parsers; not a stable API.
type ClassStep struct {
	C  *Class
	ID ExpID
}

// ClassesSkip consumes one character of each step's class in turn in an ordinary parse and reports
// whether all matched; at the first that does not it records that step's expectation.
func (p *TParser) ClassesSkip(steps []ClassStep) bool {
	for i := range steps {
		if !p.ClassFast(steps[i].C) && !p.classSkip(steps[i].C, steps[i].ID) {
			return false
		}
	}
	return true
}
