package state

// resolvedPos is the character position of a byte offset that a later error may name below the
// floor: its line and column come with it, so the error needs no index for the offset.
type resolvedPos struct {
	off, chars, line, col int
	ok                    bool
}

// Discard shadows Input.Discard for the parser: the parser's own offsets that the discard moves
// below the floor (the farthest failure, its record and the record it was taken from, and the
// anchors) resolve to their character positions first, while the index still covers them, so an
// error made at them later needs no index block that the discard frees.
func (p *Parser) Discard(keep int) {
	p.resolve(p.Farthest, &p.farthestPos, keep)
	p.resolve(p.far.pos, &p.farPos, keep)
	p.resolve(p.farPrev.pos, &p.farPrevPos, keep)
	for i := range p.Anchors {
		if a := &p.Anchors[i]; !a.resolved && a.Pos < keep {
			a.chars, a.resolved = p.Input.charIndex(a.Pos), true
			a.Line, a.Col = p.lineCol(a.Pos)
		}
	}
	p.Input.Discard(keep)
}

// resolve records the character position of off, when it lies below keep, in slot, which holds
// the last one resolved: the slots are bounded, and a parse's offsets only grow.
func (p *Parser) resolve(off int, slot *resolvedPos, keep int) {
	if off >= keep || (slot.ok && slot.off == off) {
		return
	}
	line, col := p.lineCol(off)
	*slot = resolvedPos{off: off, chars: p.Input.charIndex(off), line: line, col: col, ok: true}
}

// resolvedAt returns the resolved position of off, if Discard resolved it.
func (p *Parser) resolvedAt(off int) (resolvedPos, bool) {
	for _, r := range [...]*resolvedPos{&p.farthestPos, &p.farPos, &p.farPrevPos} {
		if r.ok && r.off == off {
			return *r, true
		}
	}
	if a := p.anchorAt(off); a != nil && a.resolved {
		return resolvedPos{off: off, chars: a.chars, line: a.Line, col: a.Col, ok: true}, true
	}
	return resolvedPos{}, false
}
