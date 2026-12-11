package state

import (
	"fmt"
	"sort"
	"strings"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
	"unicode/utf8"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// DocumentPiece is an immutable range of source text. Positions are byte offsets in both units. In
// CodePoints the text is normalized at each insertion (each invalid byte reads as U+FFFD), so it is
// valid UTF-8 and chars counts its characters, which published positions report.
type DocumentPiece struct {
	start int
	Text  string
	chars int
	// conv converts the byte offsets of Text to character positions in CodePoints; it is built by the
	// first published position in the piece.
	conv *valueimpl.Positions
}

func newDocumentPiece(text string, unit input.PositionUnit) DocumentPiece {
	if unit == input.Bytes {
		return DocumentPiece{Text: text}
	}
	if !utf8.ValidString(text) {
		text = normalizedText([]byte(text), unit) // Normalize malformed UTF-8 at each insertion.
	}
	return DocumentPiece{Text: text, chars: utf8.RuneCountInString(text)}
}

// length is the number of bytes of the piece, which are its positions.
func (p DocumentPiece) length() int { return len(p.Text) }

// units is the number of positions of the position unit that p has: its bytes in Bytes, its
// characters in CodePoints.
func (p DocumentPiece) units(unit input.PositionUnit) int {
	if unit == input.Bytes {
		return len(p.Text)
	}
	return p.chars
}

// Sub returns the bytes [from, to) of the piece as a piece of its own.
func (p DocumentPiece) Sub(from, to int, unit input.PositionUnit) DocumentPiece {
	if unit == input.Bytes {
		return DocumentPiece{Text: p.Text[from:to]}
	}
	return DocumentPiece{Text: p.Text[from:to], chars: utf8.RuneCountInString(p.Text[from:to])}
}

// charPos returns the character position of the byte offset off of the piece (CodePoints).
func (p *DocumentPiece) charPos(off int) int {
	if p.conv == nil {
		p.conv = valueimpl.NewPositions(p.Text)
	}
	return p.conv.PositionOf(off)
}

// documentPieces keeps the editable text separate from the contiguous batch and stream input paths.
// Each edit copies descriptors, not unchanged text. Positions are byte offsets in both units.
//
// Text within one piece is a substring of that piece. A text that crosses pieces is copied while the
// copies since the last edit stay shorter than the document; the text that would reach its length
// flattens the whole document into Full, and every later text slices it until the next edit. So the
// texts of a parse cost a constant each plus at most twice the length of the document, and a parse
// that takes only short texts across an edit copies only those.
type documentPieces struct {
	unit   input.PositionUnit
	Parts  []DocumentPiece
	N      int
	Full   string
	FullOK bool
	// copied is the length of the texts copied across pieces since the last edit.
	copied int
}

func NewDocumentPieces(text string, unit input.PositionUnit) *documentPieces {
	p := newDocumentPiece(text, unit)
	d := &documentPieces{unit: unit, N: p.length()}
	if d.N != 0 {
		d.Parts = []DocumentPiece{p}
	}
	return d
}

// find locates a byte position. An end position has no containing piece.
func (d *documentPieces) find(pos int) (int, int) {
	i := sort.Search(len(d.Parts), func(i int) bool {
		p := &d.Parts[i]
		return p.start+p.length() > pos
	})
	if i == len(d.Parts) {
		return i, 0
	}
	return i, pos - d.Parts[i].start
}

// At returns the byte at the byte position pos.
func (d *documentPieces) At(pos int) (byte, bool) {
	if pos < 0 || pos >= d.N {
		return 0, false
	}
	i, off := d.find(pos)
	return d.Parts[i].Text[off], true
}

// byteOf returns the byte position of the character position pos (CodePoints). A position past the
// last character is the end of the document.
func (d *documentPieces) byteOf(pos int) int {
	left := 0
	for i := range d.Parts {
		p := &d.Parts[i]
		if pos < left+p.chars {
			return p.start + p.byteOfChar(pos-left)
		}
		left += p.chars
	}
	return d.N
}

// byteOfChar returns the byte offset of the character index k of the piece (CodePoints).
func (p DocumentPiece) byteOfChar(k int) int {
	off := 0
	for n := 0; n < k; n++ {
		_, size := utf8.DecodeRuneInString(p.Text[off:])
		off += size
	}
	return off
}

// positionOf returns the character position of the byte position pos (CodePoints).
func (d *documentPieces) positionOf(pos int) int {
	n := 0
	for i := range d.Parts {
		p := &d.Parts[i]
		if pos <= p.start+p.length() {
			return n + p.charPos(pos-p.start)
		}
		n += p.chars
	}
	return n
}

// decodePieces decodes the character at the byte position i of the pieces.
func (in *Input) decodePieces(i int) (r rune, size, examined int, ok bool) {
	if i >= in.Pieces.N {
		return 0, 0, i + 1, false
	}
	var buf [utf8.UTFMax]byte
	available := min(utf8.UTFMax, in.Pieces.N-i)
	for j := 0; j < available; j++ {
		b, _ := in.Pieces.At(i + j)
		buf[j] = b
	}
	b := buf[:available]
	r, size = utf8.DecodeRune(b)
	if r == utf8.RuneError && size == 1 {
		return r, size, i + invalidLen(b), true
	}
	return r, size, i + size, true
}

// matchLiteralPieces matches the literal, whose UTF-8 bytes are bs and whose runes are rs, at the
// position of p in the pieces.
func (p *Parser) matchLiteralPieces(rs []rune, bs []byte) bool {
	var k int
	n := len(bs)
	for k < n {
		b, ok := p.Pieces.At(p.Pos + k)
		if !ok || b != bs[k] {
			break
		}
		k++
	}
	if k == n {
		p.touch(p.Pos + n)
		p.Pos += n
		return true
	}
	if p.Unit == input.Bytes && p.LiteralHasReplacement(rs) {
		return p.matchLiteralRunes(rs)
	}
	p.touch(p.Pos + k + 1)
	p.Pos += k
	return false
}

// ValidBoundary applies the byte-position edit rule to the logical sequence, including UTF-8 scalars
// that cross two immutable pieces.
func (d *documentPieces) ValidBoundary(pos int) error {
	if pos == d.N {
		return nil
	}
	b, _ := d.At(pos)
	if utf8.RuneStart(b) {
		return nil
	}
	for start := pos - 1; start >= max(0, pos-utf8.UTFMax+1); start-- {
		b, _ := d.At(start)
		if !utf8.RuneStart(b) {
			continue
		}
		var buf [utf8.UTFMax]byte
		n := min(utf8.UTFMax, d.N-start)
		for i := 0; i < n; i++ {
			b, _ := d.At(start + i)
			buf[i] = b
		}
		_, size := utf8.DecodeRune(buf[:n])
		if start+size > pos {
			return fmt.Errorf("position %d is not at a character boundary", pos)
		}
		break
	}
	return nil
}

func (d *documentPieces) partition(pos int) (before, after []DocumentPiece) {
	for _, p := range d.Parts {
		end := p.start + p.length()
		switch {
		case end <= pos:
			before = append(before, p)
		case p.start >= pos:
			after = append(after, p)
		default:
			before = append(before, p.Sub(0, pos-p.start, d.unit))
			after = append(after, p.Sub(pos-p.start, end-p.start, d.unit))
		}
	}
	return before, after
}

// HasIndex reports whether a piece has built the converter of its positions.
func (d *documentPieces) HasIndex() bool {
	for i := range d.Parts {
		if d.Parts[i].conv != nil {
			return true
		}
	}
	return false
}

// Replace replaces the bytes [start, end) with text, and returns the change in the number of bytes.
func (d *documentPieces) Replace(start, end int, text string) int {
	left, _ := d.partition(start)
	_, right := d.partition(end)
	added := newDocumentPiece(text, d.unit)
	parts := make([]DocumentPiece, 0, len(left)+len(right)+1)
	parts = append(parts, left...)
	if added.length() != 0 {
		parts = append(parts, added)
	}
	parts = append(parts, right...)
	n := 0
	for i := range parts {
		parts[i].start = n
		n += parts[i].length()
	}
	d.Parts, d.N = parts, n
	d.Full, d.FullOK, d.copied = "", false, 0
	if len(d.Parts) > 512 {
		// Bound descriptor search and references to abandoned source chunks.
		var b strings.Builder
		for _, p := range d.Parts {
			b.WriteString(p.Text)
		}
		*d = *NewDocumentPieces(b.String(), d.unit)
	}
	return added.length() - (end - start)
}

// Text returns the bytes [start, end) of the pieces.
func (d *documentPieces) Text(start, end int) string {
	if start == end {
		return ""
	}
	if !d.FullOK {
		i, offset := d.find(start)
		if p := d.Parts[i]; end <= p.start+p.length() {
			return p.Text[offset : offset+end-start]
		}
		return d.crossingText(i, start, end, nil)
	}
	return d.fullText(start, end, nil)
}

// crossingText returns the text of [start, end), which starts in part i and crosses pieces, as Text
// describes, calling spend (if not nil) with the size of each bounded step before taking it.
func (d *documentPieces) crossingText(i, start, end int, spend func(uint64)) string {
	if d.copied+(end-start) >= d.N {
		d.flatten(spend)
		return d.fullText(start, end, spend)
	}
	var b strings.Builder
	for pos := start; pos < end; i++ {
		if spend != nil {
			spend(1)
		}
		p := d.Parts[i]
		until := min(end, p.start+p.length())
		text := p.Text[pos-p.start : until-p.start]
		for off := 0; off < len(text); {
			n := min(4096, len(text)-off)
			if spend != nil {
				spend(uint64(n))
			}
			b.WriteString(text[off : off+n])
			off += n
		}
		pos = until
	}
	d.copied += end - start
	return b.String()
}

// fullText returns the bytes [start, end) of the flattened document.
func (d *documentPieces) fullText(start, end int, spend func(uint64)) string {
	return d.Full[start:end]
}

// flatten joins the pieces into Full, calling spend (if not nil) with the size of each bounded step
// before taking it. It publishes the result only once every step succeeds, so an interrupted
// flattening leaves no partial cache.
func (d *documentPieces) flatten(spend func(uint64)) {
	size := 0
	for _, p := range d.Parts {
		size = CheckedTextSize(size, len(p.Text))
	}
	var b strings.Builder
	b.Grow(size)
	for _, p := range d.Parts {
		if spend != nil {
			spend(1)
		}
		for off := 0; off < len(p.Text); {
			n := min(4096, len(p.Text)-off)
			if spend != nil {
				spend(uint64(n))
			}
			b.WriteString(p.Text[off : off+n])
			off += n
		}
	}
	d.Full, d.FullOK = b.String(), true
}

// Small Documents retain the flat representation: at 1 KiB, piece lookup and
// descriptor updates cost more than copying, while the measured 4 KiB edit
// cases improve in both position units.
const DocumentPieceMinSize = 4 << 10

func UseDocumentPieces(text string, unit input.PositionUnit) bool {
	if !DocumentPieceInput {
		return false
	}
	if unit == input.Bytes {
		return len(text) >= DocumentPieceMinSize
	}
	return utf8.RuneCountInString(text) >= DocumentPieceMinSize
}
