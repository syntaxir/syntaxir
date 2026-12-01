package libgo

import (
	"slices"
	"strings"
	"unicode/utf8"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// The text of a Document is kept in chunks (docChunk): in Bytes the bytes as given, in CodePoints
// normalized UTF-8 (each invalid byte of an edit stored as the encoding of U+FFFD). A parse reads the
// text in place as a string is read, its offsets the byte offsets of the text, and takes token text
// from the chunks, which later versions of the text share, so that a node reused across edits keeps
// only its chunk alive. An edit converts its positions to offsets through the chunks and rebuilds only
// the chunks it touches: no edit decodes or copies the whole text. The parse after an edit joins the
// chunks once into the string it reads.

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
	d.length = n
	d.chunks = cutChunks(make([]docChunk, 0, n/docChunkTarget+1), text, 0, 0, n)
	d.lastChunk, d.offsLen = 0, offsLen(d.chunks)
	d.text, d.textOK = text, true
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

// currentText returns the text of d.
func (d *documentState) currentText() string {
	if d.textOK {
		return d.text
	}
	var b strings.Builder
	n := 0
	for i := range d.chunks {
		n += len(d.chunks[i].s)
	}
	b.Grow(n)
	for i := range d.chunks {
		b.WriteString(d.chunks[i].s)
	}
	d.text, d.textOK = b.String(), true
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
	d.text, d.textOK = "", false
	cs := d.chunks
	if len(cs) == 0 {
		d.chunks = cutChunks(cs, replacement, 0, 0, k)
		d.lastChunk, d.offsLen = 0, offsLen(d.chunks)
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
	d.offsLen -= offsLen(cs[lo:hi])
	if delta := np - (hi - lo); delta > 0 {
		cs = slices.Grow(cs, delta)[:len(cs)+delta]
		copy(cs[hi+delta:], cs[hi:len(cs)-delta])
	} else if delta < 0 {
		copy(cs[hi+delta:], cs[hi:])
		clear(cs[len(cs)+delta:])
		cs = cs[:len(cs)+delta]
	}
	d.offsLen += offsLen(cutChunks(cs[lo:lo], s, atOff, at, count))
	d.chunks = cs
	d.lastChunk = lo
	return soff, eoff
}

// offsLen returns the number of the offsets of the chunks cs.
func offsLen(cs []docChunk) int {
	n := 0
	for i := range cs {
		n += len(cs[i].offs)
	}
	return n
}
