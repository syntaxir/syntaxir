package state

// The commit points of a reader parse (spec/runtime/parsing.md#reader-input). A parse that reads a
// reader runs its top call in a committed frame, and a committed call made in a committed frame runs
// its callee in one when its guard, if any, holds. The operations of commit points (bytecode
// FlowCommit, FlowAnchor and the others) act only in a committed frame: a commit point there moves the
// commit point of the parse, below which the parse may drop the input except what its anchors keep.
// A parse of a string commits no frame, so the operations do nothing in it.

// Anchor is an anchor of a reader parse: the start of an expression on a committed path, which a
// commit point keeps, with the offsets after it that the later alternatives of a choice read before
// they fail (0 for an anchor that is no choice's).
type Anchor struct {
	Pos, Keep int
}

// readerCommits is the state of the commit points of a parse.
type readerCommits struct {
	// commitCall reports that the next rule body that starts runs in a committed frame: a committed
	// call made in a committed frame sets it before it calls, the body takes it when it starts
	// (TakeCommitCall), and the call clears it when it returns, as the callee may be answered without
	// running its body. A body that starts while it is clear runs in a frame that is not committed.
	commitCall bool
	// CommitPoint is the furthest commit point that a committed frame has marked, 0 before any.
	CommitPoint int
	// Anchors are the anchors recorded on the committed paths, from the outermost.
	Anchors []Anchor
}

// BeginCommits prepares the commit points of a parse before its top call: a reader parse runs the call
// in a committed frame and anchors its start.
func (p *Parser) BeginCommits() {
	p.readerCommits = readerCommits{Anchors: p.Anchors[:0]}
	if p.ReaderCommits {
		p.commitCall = true
		p.Anchors = append(p.Anchors, Anchor{Pos: p.Pos})
	}
}

// SetCommitCall sets whether the next rule body that starts runs in a committed frame.
func (p *Parser) SetCommitCall(committed bool) { p.commitCall = committed }

// TakeCommitCall reports whether the rule body that starts runs in a committed frame, and clears it
// for the bodies that the body starts.
func (p *Parser) TakeCommitCall() bool {
	c := p.commitCall
	p.commitCall = false
	return c
}

// MarkCommitPoint marks a commit point of a committed frame at the position.
func (p *Parser) MarkCommitPoint() {
	p.CommitPoint = max(p.CommitPoint, p.Pos)
	if c := p.tune.Commits; c != nil {
		*c = append(*c, p.Pos)
	}
}

// Anchor records an anchor at pos that keeps keep offsets after it, and returns the number of anchors
// before it.
func (p *Parser) Anchor(pos, keep int) int {
	n := len(p.Anchors)
	p.Anchors = append(p.Anchors, Anchor{Pos: pos, Keep: keep})
	return n
}

// Unanchor releases the anchors recorded after the first n.
func (p *Parser) Unanchor(n int) {
	if n < len(p.Anchors) {
		p.Anchors = p.Anchors[:max(n, 0)]
	}
}
