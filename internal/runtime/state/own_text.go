package state

import (
	"sort"
	"strings"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// ownInputText is Text in a parse whose values have storage of their own: the text of the range
// [start, end) of positions, by its bytes (ownText).
func (p *Parser) ownInputText(start, end int) string {
	if start == end {
		return ""
	}
	if DocumentPieceInput && p.Pieces != nil {
		from, to := p.Pieces.byteRange(start, end)
		return p.ownText(from, to, p.Pieces.size())
	}
	s, byteAt := p.textSource()
	if byteAt == nil {
		// The input has no string: its text is a copy already.
		return p.Input.Text(start, end)
	}
	return p.ownText(byteAt(start), byteAt(end), len(s))
}

// textSource returns the string that the texts of a flat input are parts of and the function from its
// positions to its bytes, which is nil if there is no such string.
func (in *Input) textSource() (string, func(int) int) {
	switch {
	case in.SrcOK && in.Unit == input.Bytes:
		return in.Src, func(i int) int { return i }
	case in.SrcOK:
		if in.Offs == nil {
			in.buildOffs()
		}
		return in.Src, func(i int) int { return int(in.Offs[i]) }
	case in.Unit == input.Bytes:
		return "", nil
	}
	if !in.decoded {
		in.decodeSource()
	}
	if in.decWide != nil {
		return in.dec, func(i int) int { return in.decWide[i] }
	}
	return in.dec, func(i int) int { return int(in.decOffs[i]) }
}

// copyText returns a copy of the bytes [start, end) of the text of a Document (ownText). Copying a block
// is work that only a Document does, as controlledPieceText counts it.
func (p *Parser) copyText(start, end int) string {
	var charge func(uint64)
	if BudgetControlsEnabled && p.Control != nil && end-start > ownTextMax {
		charge = p.Control.ChargeDoc
	}
	var s string
	if DocumentPieceInput && p.Pieces != nil {
		s = p.Pieces.copyBytes(start, end, charge)
	} else {
		src, _ := p.textSource()
		var b strings.Builder
		b.Grow(end - start)
		writeSteps(&b, src[start:end], charge)
		s = b.String()
	}
	p.chargeValueBytes(len(s))
	return s
}

// writeSteps appends s to b in bounded steps, calling spend (if not nil) with the size of each before
// taking it.
func writeSteps(b *strings.Builder, s string, spend func(uint64)) {
	if spend == nil {
		b.WriteString(s)
		return
	}
	for off := 0; off < len(s); {
		n := min(4096, len(s)-off)
		spend(uint64(n))
		b.WriteString(s[off : off+n])
		off += n
	}
}

// size returns the length of the text in bytes.
func (d *documentPieces) size() int {
	if len(d.Parts) == 0 {
		return 0
	}
	last := &d.Parts[len(d.Parts)-1]
	return last.off + len(last.Text)
}

// byteRange returns the range of bytes of the nonempty range [start, end) of positions.
func (d *documentPieces) byteRange(start, end int) (int, int) {
	i, off := d.find(start)
	p := &d.Parts[i]
	from := p.byteAt(off, d.unit)
	if rel := off + end - start; rel <= p.length(d.unit) {
		return from, p.byteAt(rel, d.unit)
	}
	i, off = d.find(end)
	if i == len(d.Parts) {
		return from, d.size()
	}
	return from, d.Parts[i].byteAt(off, d.unit)
}

// byteAt returns the byte of the whole text at which the position i of the piece starts.
func (p *DocumentPiece) byteAt(i int, unit input.PositionUnit) int {
	if unit == input.Bytes {
		return p.off + i
	}
	return p.off + p.byteOffset(i)
}

// copyBytes returns a copy of the bytes [start, end) of the text, calling spend (if not nil) with the
// size of each bounded step before taking it.
func (d *documentPieces) copyBytes(start, end int, spend func(uint64)) string {
	i := sort.Search(len(d.Parts), func(i int) bool {
		p := &d.Parts[i]
		return p.off+len(p.Text) > start
	})
	var b strings.Builder
	b.Grow(end - start)
	for ; start < end; i++ {
		if spend != nil {
			spend(1)
		}
		p := &d.Parts[i]
		to := min(end, p.off+len(p.Text))
		writeSteps(&b, p.Text[start-p.off:to-p.off], spend)
		start = to
	}
	return b.String()
}

// pieceSource is a string that pieces are parts of, with its offsets and characters: its size in bytes
// and the bytes of the pieces that the text still has of it.
type pieceSource struct{ size, live int }

// place gives the pieces of an edited text their places in it. The pieces of a source of which the text
// has less than a quarter left are copied, so that what the text refers to stays within a constant times
// its size: the copy costs less than the part of the source that edits removed.
func (d *documentPieces) place(parts []DocumentPiece) {
	for i := range parts {
		parts[i].source.live = 0
	}
	for i := range parts {
		parts[i].source.live += len(parts[i].Text)
	}
	n, off := 0, 0
	for i := range parts {
		p := &parts[i]
		if 4*p.source.live < p.source.size {
			*p = newDocumentPiece(strings.Clone(p.Text), d.unit)
		}
		p.start, p.off = n, off
		n += p.length(d.unit)
		off += len(p.Text)
	}
	d.Parts, d.N = parts, n
}
