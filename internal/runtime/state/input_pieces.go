package state

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// DocumentPiece is an immutable range of source text. In CodePoints mode text
// is normalized to the same rune sequence that the flat Document stores.
type DocumentPiece struct {
	start int // its first position in the text
	off   int // its first byte in the text
	Text  string
	Runes []rune
	Offs  []int32
	// Large source chunks need native-width byte offsets. Ordinary chunks keep
	// the smaller table, including when they are slices of a larger document.
	LargeOffs []int
	// source is the string that the piece is a part of, with every other piece that is a part of it.
	source *pieceSource
}

func newDocumentPiece(text string, unit input.PositionUnit) DocumentPiece {
	p := documentPieceOf(text, unit)
	p.source = &pieceSource{size: len(p.Text)}
	return p
}

// documentPieceOf returns the piece of the whole of text, without its source.
func documentPieceOf(text string, unit input.PositionUnit) DocumentPiece {
	if unit == input.Bytes {
		return DocumentPiece{Text: text}
	}
	runes := []rune(text)
	if !utf8.ValidString(text) {
		text = string(runes) // Normalize malformed UTF-8 at each insertion.
	}
	if int64(len(text)) > 1<<31-1 {
		offs := make([]int, 0, len(runes)+1)
		for i := range text {
			offs = append(offs, i)
		}
		offs = append(offs, len(text))
		return DocumentPiece{Text: text, Runes: runes, LargeOffs: offs}
	}
	offs := make([]int32, 0, len(runes)+1)
	for i := range text {
		offs = append(offs, int32(i))
	}
	offs = append(offs, int32(len(text)))
	return DocumentPiece{Text: text, Runes: runes, Offs: offs}
}

// joinDocumentPieces returns the piece of the text of parts, each a piece or a part of one, with a
// source of its own. It copies their characters and offsets, which costs less than decoding the text.
func joinDocumentPieces(parts []DocumentPiece, unit input.PositionUnit) DocumentPiece {
	size, runes := 0, 0
	for _, p := range parts {
		size += len(p.Text)
		runes += len(p.Runes)
	}
	var b strings.Builder
	b.Grow(size)
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	joined := DocumentPiece{Text: b.String(), source: &pieceSource{size: size}}
	if unit == input.Bytes {
		return joined
	}
	if int64(size) > 1<<31-1 {
		return newDocumentPiece(joined.Text, unit)
	}
	joined.Runes = make([]rune, 0, runes)
	joined.Offs = make([]int32, 0, runes+1)
	at := 0
	for _, p := range parts {
		joined.Runes = append(joined.Runes, p.Runes...)
		if p.LargeOffs != nil {
			for i := range p.Runes {
				joined.Offs = append(joined.Offs, int32(at+p.byteOffset(i)))
			}
		} else {
			for _, off := range p.Offs[:len(p.Runes)] {
				joined.Offs = append(joined.Offs, int32(at)+off-p.Offs[0])
			}
		}
		at += len(p.Text)
	}
	joined.Offs = append(joined.Offs, int32(at))
	return joined
}

func (p DocumentPiece) byteOffset(i int) int {
	if p.LargeOffs != nil {
		return p.LargeOffs[i] - p.LargeOffs[0]
	}
	return int(p.Offs[i] - p.Offs[0])
}

func (p DocumentPiece) length(unit input.PositionUnit) int {
	if unit == input.Bytes {
		return len(p.Text)
	}
	return len(p.Runes)
}

func (p DocumentPiece) Sub(from, to int, unit input.PositionUnit) DocumentPiece {
	if unit == input.Bytes {
		return DocumentPiece{Text: p.Text[from:to], source: p.source}
	}
	lo, hi := p.byteOffset(from), p.byteOffset(to)
	sub := DocumentPiece{Text: p.Text[lo:hi], Runes: p.Runes[from:to], source: p.source}
	if p.LargeOffs != nil {
		sub.LargeOffs = p.LargeOffs[from : to+1]
	} else {
		sub.Offs = p.Offs[from : to+1]
	}
	return sub
}

func (p DocumentPiece) Substring(from, to int, unit input.PositionUnit) string {
	if unit == input.Bytes {
		return p.Text[from:to]
	}
	lo, hi := p.byteOffset(from), p.byteOffset(to)
	return p.Text[lo:hi]
}

// documentPieces keeps the editable text separate from the contiguous batch
// and stream input paths. An edit copies the text around it, not the rest of
// the document (Replace).
//
// Text within one piece is a substring of that piece. A text that crosses
// pieces is copied while the copies since the last edit stay shorter than the
// document; the text that would reach its length flattens the whole document
// into Full, and every later text slices it until the next edit (in code
// points through an offset table built when a text first needs it). So the texts of a parse cost a constant each
// plus at most twice the length of the document, and a parse that takes only
// short texts across an edit copies only those.
type documentPieces struct {
	unit   input.PositionUnit
	Parts  []DocumentPiece
	N      int
	Full   string
	FullOK bool
	// In code points, the offset table of Full (one of the two, as for a piece).
	fullOffs      []int32
	fullLargeOffs []int
	// copied is the length of the texts copied across pieces since the last edit.
	copied int
	// last is the piece that find found last, where the next position usually is.
	last int
}

func NewDocumentPieces(text string, unit input.PositionUnit) *documentPieces {
	p := newDocumentPiece(text, unit)
	d := &documentPieces{unit: unit, N: p.length(unit)}
	if d.N != 0 {
		d.Parts = []DocumentPiece{p}
	}
	return d
}

// find locates a logical position. An end position has no containing piece.
func (d *documentPieces) find(pos int) (int, int) {
	if d.last < len(d.Parts) {
		p := &d.Parts[d.last]
		if off := pos - p.start; off >= 0 && off < p.length(d.unit) {
			return d.last, off
		}
	}
	i := sort.Search(len(d.Parts), func(i int) bool {
		p := &d.Parts[i]
		return p.start+p.length(d.unit) > pos
	})
	if i == len(d.Parts) {
		return i, 0
	}
	d.last = i
	return i, pos - d.Parts[i].start
}

func (d *documentPieces) At(pos int) (rune, bool) {
	if pos < 0 || pos >= d.N {
		return 0, false
	}
	i, off := d.find(pos)
	if d.unit == input.Bytes {
		return rune(d.Parts[i].Text[off]), true
	}
	return d.Parts[i].Runes[off], true
}

func (in *Input) decodePieces(i int) (r rune, size, examined int, ok bool) {
	if i >= in.Pieces.N {
		return 0, 0, i + 1, false
	}
	if in.Unit == input.CodePoints {
		r, _ = in.Pieces.At(i)
		return r, 1, i + 1, true
	}
	var buf [utf8.UTFMax]byte
	available := min(utf8.UTFMax, in.Pieces.N-i)
	for j := 0; j < available; j++ {
		b, _ := in.Pieces.At(i + j)
		buf[j] = byte(b)
	}
	b := buf[:available]
	r, size = utf8.DecodeRune(b)
	if r == utf8.RuneError && size == 1 {
		return r, size, i + invalidLen(b), true
	}
	return r, size, i + size, true
}

func (p *Parser) matchLiteralPieces(rs []rune, bs []byte) bool {
	var k, n int
	if p.Unit == input.Bytes {
		n = len(bs)
		for k < n {
			b, ok := p.Pieces.At(p.Pos + k)
			if !ok || byte(b) != bs[k] {
				break
			}
			k++
		}
	} else {
		n = len(rs)
		for k < n {
			r, ok := p.Pieces.At(p.Pos + k)
			if !ok || r != rs[k] {
				break
			}
			k++
		}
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

// ValidBoundary applies the byte-position edit rule to the logical sequence,
// including UTF-8 scalars that cross two immutable pieces.
func (d *documentPieces) ValidBoundary(pos int) error {
	if d.unit != input.Bytes || pos == d.N {
		return nil
	}
	b, _ := d.At(pos)
	if utf8.RuneStart(byte(b)) {
		return nil
	}
	for start := pos - 1; start >= max(0, pos-utf8.UTFMax+1); start-- {
		b, _ := d.At(start)
		if !utf8.RuneStart(byte(b)) {
			continue
		}
		var buf [utf8.UTFMax]byte
		n := min(utf8.UTFMax, d.N-start)
		for i := 0; i < n; i++ {
			b, _ := d.At(start + i)
			buf[i] = byte(b)
		}
		_, size := utf8.DecodeRune(buf[:n])
		if start+size > pos {
			return fmt.Errorf("position %d is not at a character boundary", pos)
		}
		break
	}
	return nil
}

// documentPieceMin is the least length of a piece of a longer text, so that a text of n positions has
// at most n/documentPieceMin+1 pieces after any edits.
const documentPieceMin = 2 << 10

// documentPieceMax is the greatest length of a piece that an edit makes, except one that replaces the
// whole text. A remainder of a piece keeps the storage of all of it, so it bounds the text that edits
// have removed and that a piece still holds to a constant factor of the piece.
const documentPieceMax = 32 << 10

// Replace replaces the positions [start, end) with text and returns the change in length. It copies
// the inserted text and at most a few times documentPieceMin positions around it, and moves the
// descriptors of the pieces after the edit; every other piece stays as it is, unless little of its
// source is left (place). The descriptors change in place: the copies of d that a snapshot or a batch
// of edits reads are not kept past it.
func (d *documentPieces) Replace(start, end int, text string) int {
	added := newDocumentPiece(text, d.unit)
	m := added.length(d.unit)
	delta := m - (end - start)
	if m == 0 && delta == 0 {
		return 0
	}
	d.Full, d.FullOK, d.fullOffs, d.fullLargeOffs, d.copied = "", false, nil, nil, 0

	// The pieces [lo, hi) are replaced: left and right are what remains of them on both sides.
	lo, from := d.find(start)
	hi := lo
	var left, right DocumentPiece
	if from > 0 {
		left = d.Parts[lo].Sub(0, from, d.unit)
		hi++
	}
	for hi < len(d.Parts) && d.Parts[hi].start < end {
		hi++
	}
	if hi > lo {
		last := d.Parts[hi-1]
		if n := last.length(d.unit); last.start+n > end {
			right = last.Sub(end-last.start, n, d.unit)
		}
	}

	// The middle piece, of m positions, is the inserted text with what it takes from both sides: all of
	// a remainder too short for a piece, and enough of the text beside it not to be too short itself.
	middle := append(make([]DocumentPiece, 0, 4), added)
	take := func(n int) int {
		switch {
		case n < documentPieceMin:
			return n
		case m == 0 || m >= documentPieceMin:
			return 0
		case n < 2*documentPieceMin:
			return n
		}
		return documentPieceMin
	}
	fromLeft := func() {
		n := left.length(d.unit)
		if k := take(n); k > 0 {
			middle, m = slices.Insert(middle, 0, left.Sub(n-k, n, d.unit)), m+k
			left = left.Sub(0, n-k, d.unit)
		}
	}
	fromRight := func() {
		n := right.length(d.unit)
		if k := take(n); k > 0 {
			middle, m = append(middle, right.Sub(0, k, d.unit)), m+k
			right = right.Sub(k, n, d.unit)
		}
	}
	fromLeft()
	fromRight()
	fromLeft() // a middle that only a short right remainder began may still be too short
	if m > 0 && m < documentPieceMin && left.length(d.unit) == 0 && lo > 0 {
		lo--
		left = d.Parts[lo]
		fromLeft()
	}
	if m > 0 && m < documentPieceMin && right.length(d.unit) == 0 && hi < len(d.Parts) {
		right = d.Parts[hi]
		hi++
		fromRight()
	}

	parts := make([]DocumentPiece, 0, 3)
	if left.length(d.unit) > 0 {
		parts = append(parts, left)
	}
	switch {
	case m == 0:
	case m <= documentPieceMax || m == d.N+delta:
		if m != added.length(d.unit) {
			added = joinDocumentPieces(middle, d.unit)
		}
		parts = append(parts, added)
	default:
		whole := joinDocumentPieces(middle, d.unit)
		count := (m + documentPieceMax - 1) / documentPieceMax
		for i := range count {
			part := whole.Sub(m*i/count, m*(i+1)/count, d.unit)
			parts = append(parts, joinDocumentPieces([]DocumentPiece{part}, d.unit))
		}
	}
	if right.length(d.unit) > 0 {
		parts = append(parts, right)
	}

	d.place(slices.Replace(d.Parts, lo, hi, parts...))
	return delta
}

func (d *documentPieces) Text(start, end int) string {
	if start == end {
		return ""
	}
	if !d.FullOK {
		i, offset := d.find(start)
		if p := d.Parts[i]; end <= p.start+p.length(d.unit) {
			return p.Substring(offset, offset+end-start, d.unit)
		}
		return d.crossingText(i, start, end, nil)
	}
	return d.fullText(start, end, nil)
}

// crossingText returns the text of [start, end), which starts in part i and crosses pieces, as
// Text describes, calling spend (if not nil) with the size of each bounded step before taking it.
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
		until := min(end, p.start+p.length(d.unit))
		text := p.Substring(pos-p.start, until-p.start, d.unit)
		writeSteps(&b, text, spend)
		pos = until
	}
	d.copied += end - start
	return b.String()
}

// fullText returns the text of [start, end) from the flattened document. In code points, the
// first text that is not the whole document builds the offset table of Full, calling spend (if
// not nil) with the size of each bounded step before taking it; reading the whole document, as
// Document.Text does, needs no table.
func (d *documentPieces) fullText(start, end int, spend func(uint64)) string {
	if d.unit == input.Bytes {
		return d.Full[start:end]
	}
	if start == 0 && end == d.N {
		return d.Full
	}
	if d.fullOffs == nil && d.fullLargeOffs == nil {
		d.buildFullOffs(spend)
	}
	if d.fullLargeOffs != nil {
		return d.Full[d.fullLargeOffs[start]:d.fullLargeOffs[end]]
	}
	return d.Full[d.fullOffs[start]:d.fullOffs[end]]
}

// flatten joins the pieces into Full, calling spend (if not nil) with the size of each bounded
// step before taking it. It publishes the result only once every step succeeds, so an
// interrupted flattening leaves no partial cache.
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
		writeSteps(&b, p.Text, spend)
	}
	d.Full, d.FullOK = b.String(), true
}

// buildFullOffs builds the offset table of Full in code points, as flatten charges its steps; an
// interrupted build publishes no table.
func (d *documentPieces) buildFullOffs(spend func(uint64)) {
	var offs []int32
	var large []int
	if int64(len(d.Full)) > 1<<31-1 {
		large = make([]int, 0, d.N+1)
	} else {
		offs = make([]int32, 0, d.N+1)
	}
	for i := 0; i < len(d.Full); {
		if spend != nil {
			spend(uint64(min(4096, len(d.Full)-i)))
		}
		for end := min(i+4096, len(d.Full)); i < end; {
			if large != nil {
				large = append(large, i)
			} else {
				offs = append(offs, int32(i))
			}
			_, size := utf8.DecodeRuneInString(d.Full[i:])
			i += size
		}
	}
	if large != nil {
		d.fullLargeOffs = append(large, len(d.Full))
	} else {
		d.fullOffs = append(offs, int32(len(d.Full)))
	}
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
