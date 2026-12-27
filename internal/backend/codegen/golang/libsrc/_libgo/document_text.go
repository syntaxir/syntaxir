package libgo

import (
	"math/bits"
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
// off, as the string s. In CodePoints, unless s is ASCII, index holds the blocks of the position
// index of s (posIndex), from its first byte, in one allocation: for each of the nb blocks of the
// bytes [64b, 64b+64) of s, the mask of the bytes at which a code point starts (index[b]), then the
// code points of s before each block, two 32-bit counts to a word (blockCount). The chunk holds
// normalized UTF-8 cut at character boundaries, so no block carries a character into the next from the
// chunk's start or is invalid, and every mask is the complement of the continuation bytes. index is
// nil in Bytes and when s is ASCII, where offsets equal indexes.
type docChunk struct {
	s     string
	off   int
	start int
	n     int
	index []uint64
}

// docChunkTarget is the number of units of a chunk, between docChunkTarget and twice that
// unless the text is shorter (cutChunks). An edit that leaves a chunk shorter than docChunkMin
// joins it to a neighbor.
const (
	docChunkTarget = 4096
	docChunkMin    = docChunkTarget / 4
)

// byteAt returns the byte offset in c.s of its unit i (0 <= i <= c.n): the last block whose count is
// at most i, by a binary search, then the select of the character in its mask.
func (c *docChunk) byteAt(i int) int {
	if c.index == nil {
		return i
	}
	if i == c.n {
		return len(c.s)
	}
	b := sort.Search(c.blocks(), func(k int) bool { return c.blockCount(k) > i }) - 1
	return b<<posBlockBits + selectBit(c.index[b], i-c.blockCount(b))
}

// position returns the unit of c at its byte offset rel (0 <= rel <= len(c.s)), a character boundary.
func (c *docChunk) position(rel int) int {
	if c.index == nil {
		return rel
	}
	if rel >= len(c.s) {
		return c.n
	}
	b := rel >> posBlockBits
	return c.blockCount(b) + bits.OnesCount64(c.index[b]&(1<<uint(rel&(posBlock-1))-1))
}

// blocks returns the number of blocks of c's text.
func (c *docChunk) blocks() int { return (len(c.s) + posBlock - 1) >> posBlockBits }

// blockCount returns the code points of c's text before its block b.
func (c *docChunk) blockCount(b int) int {
	return int(uint32(c.index[c.blocks()+b>>1] >> (32 * uint(b&1))))
}

// indexChunk builds the blocks of c, whose text is valid UTF-8 that starts at a character boundary.
func (c *docChunk) indexChunk() {
	nb := c.blocks()
	c.index = make([]uint64, nb+(nb+1)/2)
	chars := 0
	for b := range nb {
		start := b << posBlockBits
		m := leadMask(c.s, start, min(start+posBlock, len(c.s)))
		c.index[b] = m
		c.index[nb+b>>1] |= uint64(chars) << (32 * uint(b&1))
		chars += bits.OnesCount64(m)
	}
}

// setText sets the text of d to text, valid UTF-8 in CodePoints.
func (d *documentState) setText(text string) {
	n := d.unitsOf(text)
	d.length = n
	d.chunks = cutChunks(make([]docChunk, 0, n/docChunkTarget+1), text, 0, 0, n)
	d.lastChunk, d.indexWords = 0, chunkIndexWords(d.chunks)
	d.buf, d.text, d.textOK = nil, text, true
	d.setASCII()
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
		if d.chunks[i].index != nil {
			d.ascii = d.chunks[i].off
			break
		}
	}
}

// positionOf returns the position in CodePoints of the offset off, a character boundary of the text or
// its end, through the chunk that holds it: its start, then the constant-time step of its blocks.
func (d *documentState) positionOf(off int) int {
	if len(d.chunks) == 0 {
		return 0
	}
	c := &d.chunks[d.chunkAtOffset(off)]
	return c.start + c.position(off-c.off)
}

// segment is posIndex.segment through the chunk that holds the offset off: the whole of a chunk
// without blocks, whose offsets are positions from its start.
func (d *documentState) segment(off int) (first, last int, ok bool) {
	if len(d.chunks) == 0 {
		return 0, 0, false
	}
	c := &d.chunks[d.chunkAtOffset(off)]
	rel := off - c.off
	if rel >= len(c.s) {
		return 0, 0, false
	}
	if c.index == nil {
		return c.off, c.off + len(c.s) - 1, true
	}
	first, last, ok = maskSegment(c.index[rel>>posBlockBits], rel)
	return c.off + first, c.off + last, ok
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
				c.indexChunk()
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
	last := &d.chunks[len(d.chunks)-1]
	lo := max(0, at-utf8.UTFMax+1)
	s, _ := d.textOf(lo, min(last.off+len(last.s), at+utf8.UTFMax))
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
		d.chunks = cutChunks(cs, replacement, 0, 0, k)
		d.lastChunk, d.indexWords = 0, chunkIndexWords(d.chunks)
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
	s := first.s[:sb] + replacement + last.s[eb:]
	at, atOff := first.start, first.off
	count := m - n + last.start + last.n - at
	hi++
	if count < docChunkMin && hi-lo < len(cs) {
		if hi < len(cs) {
			s, count = s+cs[hi].s, count+cs[hi].n
			hi++
		} else {
			lo--
			s, count, at, atOff = cs[lo].s+s, count+cs[lo].n, cs[lo].start, cs[lo].off
		}
	}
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
	d.indexWords -= chunkIndexWords(cs[lo:hi])
	if delta := np - (hi - lo); delta > 0 {
		cs = slices.Grow(cs, delta)[:len(cs)+delta]
		copy(cs[hi+delta:], cs[hi:len(cs)-delta])
	} else if delta < 0 {
		copy(cs[hi+delta:], cs[hi:])
		clear(cs[len(cs)+delta:])
		cs = cs[:len(cs)+delta]
	}
	d.indexWords += chunkIndexWords(cutChunks(cs[lo:lo], s, atOff, at, count))
	d.chunks = cs
	d.lastChunk = lo
	d.spliceBuf(soff, eoff, replacement)
	d.setASCII()
	return soff, eoff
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

// chunkIndexWords returns the number of the words of the index blocks of the chunks cs.
func chunkIndexWords(cs []docChunk) int {
	n := 0
	for i := range cs {
		n += len(cs[i].index)
	}
	return n
}
