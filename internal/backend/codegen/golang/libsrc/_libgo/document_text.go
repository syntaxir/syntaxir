package libgo

import (
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
	"unsafe"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// The text of a Document is kept in chunks (docChunk): in Bytes the bytes as given, in CodePoints
// normalized UTF-8 (each invalid byte of an edit stored as the encoding of U+FFFD). Token text comes
// from the chunks, which later versions of the text share, so that a node reused across edits keeps
// only its chunk alive. The chunks also convert between positions and offsets: an edit converts its
// positions through them, and a parse in CodePoints the offsets that it reports (positionOf).
//
// A parse reads the whole text in place as a string is read, its offsets the byte offsets of the
// text (source): the text as given, which making the Document does not read in Bytes, until the first
// edit, which copies it once into a buffer, and then the buffer, which the edits change in place. An
// edit rebuilds only the chunks it touches and moves the bytes of the buffer after it by its change in
// length, so that no later edit allocates, decodes or indexes in proportion to the text, and no parse
// joins or indexes the text again. No text that a parse returns aliases the buffer.

// docChunk is a piece of the text of a Document: the units [start, start+n) of the text, at the offset
// off, as the string s. offs holds the byte offset in s of every docOffsStride-th of its code points,
// from the first, in CodePoints; it is nil in Bytes and when s is ASCII, where offsets equal
// indexes.
type docChunk struct {
	s     string
	off   int
	start int
	n     int
	offs  []int32
}

// docChunkTarget is the number of units of a chunk, between docChunkTarget and twice that
// unless the text is shorter (cutChunks). An edit that leaves a chunk shorter than docChunkMin
// joins it to a neighbor.
// docOffsStride is the distance between the code points of a chunk whose byte offsets it keeps:
// the offsets cost 4/docOffsStride bytes per code point, and finding the offset of a code point
// decodes fewer than docOffsStride code points.
const (
	docChunkTarget = 4096
	docChunkMin    = docChunkTarget / 4
	docOffsStride  = 32
)

// byteAt returns the byte offset in c.s of its unit i (0 <= i <= c.n).
func (c *docChunk) byteAt(i int) int {
	if c.offs == nil {
		return i
	}
	if i == c.n {
		return len(c.s)
	}
	b := int(c.offs[i/docOffsStride])
	for range i % docOffsStride {
		_, size := utf8.DecodeRuneInString(c.s[b:])
		b += size
	}
	return b
}

// setText sets the text of d to text, valid UTF-8 in CodePoints.
func (d *documentState) setText(text string) {
	n := d.unitsOf(text)
	d.length, d.longest = n, n
	d.chunks = cutChunks(make([]docChunk, 0, n/docChunkTarget+1), text, 0, 0, n)
	d.lastChunk, d.offsLen = 0, offsLen(d.chunks)
	d.buf, d.given, d.text, d.textOK = nil, len(text), text, true
	d.setASCII()
}

// docTextSlack is the number of times the length of the text that the storage of the text may have when
// the history is dropped (releaseText).
const docTextSlack = 4

// releaseText lets go of storage of the text that is much larger than the text, after edits that deleted
// most of it: the buffer, the list of the chunks and, where chunks are parts of the text as given, that text.
// It copies at most the text, and only when the storage is more than docTextSlack times as long, so it is
// for a drop of the history (resetHistory), after which the next parse reads the whole text anyway. Before
// the first edit the text as given is the text.
func (d *documentState) releaseText() {
	if d.buf == nil {
		return
	}
	size := len(d.buf)
	if cap(d.buf) > docTextSlack*size {
		b := make([]byte, size)
		copy(b, d.buf)
		d.buf = b
	}
	if cap(d.chunks) > docTextSlack*len(d.chunks) {
		cs := make([]docChunk, len(d.chunks))
		copy(cs, d.chunks)
		d.chunks = cs
	}
	if d.given > docTextSlack*size {
		for i := range d.chunks {
			d.chunks[i].s = strings.Clone(d.chunks[i].s)
		}
		d.given = 0
	}
}

// docBufSlack sets the room that the buffer keeps past the text when it grows: a 1/docBufSlack part
// of the text, so that a run of insertions reallocates it a logarithmic number of times.
const docBufSlack = 8

// source returns the whole text of d as the string that a parse reads: the text as given before the
// first edit, and after it the buffer, which the next edit changes, so that no string of it may
// outlive the parse (Parser.Text takes token text from the chunks).
func (d *documentState) source() string {
	if d.buf == nil {
		return d.text
	}
	return unsafe.String(unsafe.SliceData(d.buf), len(d.buf))
}

// setASCII sets d.ascii, the end of the ASCII prefix of the text in CodePoints: the offset of the
// first chunk with a multi-byte character, or one past the end of the text if it has none, so that
// every offset below it is its own position (Parser.posFast).
func (d *documentState) setASCII() {
	d.ascii = len(d.source()) + 1
	for i := range d.chunks {
		if d.chunks[i].offs != nil {
			d.ascii = d.chunks[i].off
			break
		}
	}
}

// positionOf returns the position in CodePoints of the offset off, a character boundary of the text or
// its end, through the chunk that holds it: its start, then the code points from the nearest of the
// offsets that it keeps, whose lead bytes, as the text is valid UTF-8, are its characters.
func (d *documentState) positionOf(off int) int {
	if len(d.chunks) == 0 {
		return 0
	}
	c := &d.chunks[d.chunkAtOffset(off)]
	rel := off - c.off
	if c.offs == nil {
		return c.start + rel
	}
	if rel >= len(c.s) {
		return c.start + c.n
	}
	k := sort.Search(len(c.offs), func(i int) bool { return int(c.offs[i]) > rel }) - 1
	return c.start + k*docOffsStride + leadBytes(c.s[c.offs[k]:rel])
}

// cutChunks appends to cs the chunks of s, of n units, bytes if s has n bytes and code points of valid
// UTF-8 otherwise, that start at the offset off and the position start of the text: n/docChunkTarget
// chunks of about equal length, or one if n is shorter, and none for an empty s. The chunks are
// substrings of s. editText relies on that count.
func cutChunks(cs []docChunk, s string, off, start, n int) []docChunk {
	if n == 0 {
		return cs
	}
	pieces := max(1, n/docChunkTarget)
	size, extra := n/pieces, n%pieces
	for i := range pieces {
		m := size
		if i < extra {
			m++
		}
		c := docChunk{off: off, start: start, n: m}
		if len(s) == n {
			// The units of the rest of s are its bytes: Bytes, or ASCII.
			c.s = s[:m]
		} else {
			end := 0
			for range m {
				_, size := utf8.DecodeRuneInString(s[end:])
				end += size
			}
			c.s = s[:end]
			if len(c.s) != m {
				c.offs = make([]int32, 0, (m+docOffsStride-1)/docOffsStride)
				b := 0
				for j := range m {
					if j%docOffsStride == 0 {
						c.offs = append(c.offs, int32(b))
					}
					_, size := utf8.DecodeRuneInString(c.s[b:])
					b += size
				}
			}
		}
		cs = append(cs, c)
		s = s[len(c.s):]
		off += len(c.s)
		start += m
		n -= m
	}
	return cs
}

// chunkAt returns the index of the chunk of the code point pos, or of the last chunk if pos is the
// length of the text. The text has at least one chunk.
func (d *documentState) chunkAt(pos int) int {
	cs := d.chunks
	if i := d.lastChunk; i < len(cs) && cs[i].start <= pos && (pos < cs[i].start+cs[i].n || i == len(cs)-1) {
		return i
	}
	i, _ := slices.BinarySearchFunc(cs, pos, func(c docChunk, pos int) int {
		switch {
		case c.start+c.n <= pos:
			return -1
		case c.start > pos:
			return 1
		}
		return 0
	})
	i = min(i, len(cs)-1)
	d.lastChunk = i
	return i
}

// chunkAtOffset returns the index of the chunk of the offset off, or of the last chunk if off is the
// length of the text. The text has at least one chunk.
func (d *documentState) chunkAtOffset(off int) int {
	cs := d.chunks
	if i := d.lastChunk; i < len(cs) && cs[i].off <= off && (off < cs[i].off+len(cs[i].s) || i == len(cs)-1) {
		return i
	}
	i, _ := slices.BinarySearchFunc(cs, off, func(c docChunk, off int) int {
		switch {
		case c.off+len(c.s) <= off:
			return -1
		case c.off > off:
			return 1
		}
		return 0
	})
	i = min(i, len(cs)-1)
	d.lastChunk = i
	return i
}

// offsetAt returns the offset of the position pos, at most the length of the text in its unit.
func (d *documentState) offsetAt(pos int) int {
	if len(d.chunks) == 0 {
		return 0
	}
	c := &d.chunks[d.chunkAt(pos)]
	return c.off + c.byteAt(pos-c.start)
}

// textOf returns the text of the offsets [start, end), character boundaries: a substring of a chunk,
// or a copy when the range spans chunks, which it reports. A token's text so shares the storage of
// the chunk, which later versions of the text keep while they leave it unedited, instead of the
// joined text a parse reads, which the next edit replaces.
func (d *documentState) textOf(start, end int) (string, bool) {
	if start == end {
		return "", false
	}
	i := d.chunkAtOffset(start)
	c := &d.chunks[i]
	if end <= c.off+len(c.s) {
		return c.s[start-c.off : end-c.off], false
	}
	var b strings.Builder
	b.Grow(end - start)
	for ; start < end; i++ {
		c := &d.chunks[i]
		to := min(end, c.off+len(c.s))
		b.WriteString(c.s[start-c.off : to-c.off])
		start = to
	}
	return b.String(), true
}

// size returns the length of the text in bytes, that of its encoding in CodePoints.
func (d *documentState) size() int {
	if len(d.chunks) == 0 {
		return 0
	}
	last := &d.chunks[len(d.chunks)-1]
	return last.off + len(last.s)
}

// copyText returns a copy of the text of the byte range [start, end) of the Document (ownText).
func (p *Parser) copyText(start, end int) string {
	s, copied := p.Document.textOf(start, end)
	if !copied {
		s = strings.Clone(s)
	}
	p.chargeValueBytes(len(s))
	return s
}

// units returns the length of the text in the position unit, without reading it.
func (d *documentState) units() int { return d.length }

// unitsOf returns the length of s in the position unit of d.
func (d *documentState) unitsOf(s string) int {
	if d.unit == sxirinput.Bytes {
		return len(s)
	}
	return utf8.RuneCountInString(s)
}

// around returns the bytes of the text from up to utf8.UTFMax-1 bytes before the offset at to up to
// utf8.UTFMax after it, and the offset of at in them, for a check of a boundary in Bytes.
func (d *documentState) around(at int) (string, int) {
	if len(d.chunks) == 0 {
		return "", 0
	}
	lo := max(0, at-utf8.UTFMax+1)
	s, _ := d.textOf(lo, min(d.size(), at+utf8.UTFMax))
	return s, at - lo
}

// currentText returns the text of d: the text as given until the first edit, and after it a copy of
// the buffer, made once for each version of the text that it is asked for. Before the first edit
// textOK holds and the buffer is nil.
func (d *documentState) currentText() string {
	if !d.textOK {
		d.text, d.textOK = string(d.buf), true
	}
	return d.text
}

// editText replaces the positions [start, end) of the text with replacement, valid UTF-8 in
// CodePoints, of k units, in the chunks that hold them, which it rebuilds from their text before start, the
// replacement and their text from end, joining a neighbor to them if that is shorter than
// docChunkMin. The chunks after them shift by the deltas. It returns the offsets of start and end
// before the edit.
func (d *documentState) editText(start, end int, replacement string) (int, int) {
	k := d.unitsOf(replacement)
	n := d.length
	m := n + k - (end - start)
	d.length = m
	if d.buf == nil {
		// The first edit makes the buffer from the text as given, which it then no longer holds.
		t := d.text
		d.buf = append(make([]byte, 0, len(t)+len(t)/docBufSlack+len(replacement)), t...)
	}
	d.text, d.textOK = "", false
	cs := d.chunks
	if len(cs) == 0 {
		d.chunks = ownChunks(cutChunks(cs, joinText(replacement), 0, 0, k))
		d.lastChunk, d.offsLen = 0, offsLen(d.chunks)
		d.spliceBuf(0, 0, replacement)
		d.setASCII()
		return 0, 0
	}
	lo := d.chunkAt(start)
	hi := lo
	if end > start {
		hi = d.chunkAt(end - 1)
	}
	first, last := &cs[lo], &cs[hi]
	sb, eb := first.byteAt(start-first.start), last.byteAt(end-last.start)
	soff, eoff := first.off+sb, last.off+eb
	before, after, prev, next := first.s[:sb], last.s[eb:], "", ""
	at, atOff := first.start, first.off
	count := m - n + last.start + last.n - at
	hi++
	if count < docChunkMin && hi-lo < len(cs) {
		if hi < len(cs) {
			next, count = cs[hi].s, count+cs[hi].n
			hi++
		} else {
			lo--
			prev, count, at, atOff = cs[lo].s, count+cs[lo].n, cs[lo].start, cs[lo].off
		}
	}
	s := joinText(prev, before, replacement, after, next)
	shift := len(replacement) - (eoff - soff)
	for j := hi; j < len(cs); j++ {
		cs[j].start += m - n
		cs[j].off += shift
	}
	// The new chunks take the places of cs[lo:hi], which first make room for them in place, so that
	// an edit allocates no list of chunks.
	np := 0
	if count > 0 {
		np = max(1, count/docChunkTarget)
	}
	d.offsLen -= offsLen(cs[lo:hi])
	if delta := np - (hi - lo); delta > 0 {
		cs = slices.Grow(cs, delta)[:len(cs)+delta]
		copy(cs[hi+delta:], cs[hi:len(cs)-delta])
	} else if delta < 0 {
		copy(cs[hi+delta:], cs[hi:])
		clear(cs[len(cs)+delta:])
		cs = cs[:len(cs)+delta]
	}
	d.offsLen += offsLen(ownChunks(cutChunks(cs[lo:lo], s, atOff, at, count)))
	d.chunks = cs
	d.lastChunk = lo
	d.spliceBuf(soff, eoff, replacement)
	d.setASCII()
	return soff, eoff
}

// joinText returns the texts joined, in storage of its own also when only one of them is not empty, so that a
// chunk keeps neither the text of the caller nor the chunk that it was a part of.
func joinText(texts ...string) string {
	n := 0
	for _, s := range texts {
		n += len(s)
	}
	var b strings.Builder
	b.Grow(n)
	for _, s := range texts {
		b.WriteString(s)
	}
	return b.String()
}

// ownChunks gives each of the chunks cs of one text storage of its own, if there are several, so that a
// chunk that later edits leave does not keep the rest of a long replacement. It returns cs.
func ownChunks(cs []docChunk) []docChunk {
	if len(cs) > 1 {
		for i := range cs {
			cs[i].s = strings.Clone(cs[i].s)
		}
	}
	return cs
}

// spliceBuf replaces the bytes [soff, eoff) of the buffer with replacement in place, moving the bytes
// after them, and grows the buffer with room for more (docBufSlack) when it has none.
func (d *documentState) spliceBuf(soff, eoff int, replacement string) {
	b := d.buf
	n := len(b) + len(replacement) - (eoff - soff)
	if n > cap(b) {
		nb := make([]byte, n, n+n/docBufSlack+1)
		copy(nb, b[:soff])
		copy(nb[soff:], replacement)
		copy(nb[soff+len(replacement):], b[eoff:])
		d.buf = nb
		return
	}
	if len(replacement) != eoff-soff {
		b = b[:max(len(b), n)]
		copy(b[soff+len(replacement):], b[eoff:len(d.buf)])
	}
	copy(b[soff:], replacement)
	d.buf = b[:n]
}

// offsLen returns the number of the offsets of the chunks cs.
func offsLen(cs []docChunk) int {
	n := 0
	for i := range cs {
		n += len(cs[i].offs)
	}
	return n
}
