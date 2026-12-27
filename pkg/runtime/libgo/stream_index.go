package libgo

import (
	"fmt"
	"unicode/utf8"
	"unsafe"
)

// windowIndex is the position index of the window of a stream in code points: a posIndex of the input
// from the offset from on, a multiple of the block, so that a block covers the same offsets of the
// stream wherever the window starts. Its counts are positions of the stream; its offsets (next)
// are relative to from. It holds only decided blocks: those whose bytes are loaded, with the bytes
// that decide their last character, or whose input has ended.
type windowIndex struct {
	posIndex
	started bool
	// first is the block at which the index started, that of the end of the ASCII prefix.
	first int
	from  int
	// needed is the end of the blocks of the stream that the conversions of the parse have needed,
	// decided or not, so that it does not depend on how the input arrives.
	needed int
}

// start starts the index at the block of ascii, the end of the stream's ASCII prefix, up to which
// offsets are positions.
func (x *windowIndex) start(ascii int) {
	x.first = ascii >> posBlockBits
	x.from = x.first << posBlockBits
	x.started, x.next, x.chars = true, 0, x.from
}

// drop frees the blocks below the offset keep, a multiple of the block. The index is built through the
// commit point (extend), which lies after keep.
func (x *windowIndex) drop(keep int) {
	k := (keep - x.from) >> posBlockBits
	if k <= 0 {
		return
	}
	x.counts = x.counts[:copy(x.counts, x.counts[k:])]
	x.starts = x.starts[:copy(x.starts, x.starts[k:])]
	x.from += k << posBlockBits
	x.next -= k << posBlockBits
}

// extend builds the decided blocks of the index through the block of the offset off, starting the
// index if needed, once the stream has loaded a character past its ASCII prefix.
func (s *streamInput) extend(off int) {
	x := &s.index
	if !x.started {
		x.start(s.ascii)
	}
	b := (off - x.from) >> posBlockBits
	if b < len(x.counts) {
		return
	}
	w := s.bs[x.from-s.base:]
	if !s.eof {
		// The blocks loaded whole, without the last if its last character needs more bytes.
		n := len(w) >> posBlockBits
		if n > 0 {
			end := n << posBlockBits
			j := end - 1
			for j > end-utf8.UTFMax && w[j]&0xC0 == 0x80 {
				j--
			}
			if !utf8.FullRune(w[j:]) {
				n--
			}
		}
		b = min(b, n-1)
	}
	if b < len(x.counts) {
		return
	}
	// The view of the window lasts for the build only: the window moves and grows after it.
	x.src = unsafe.String(unsafe.SliceData(w), len(w))
	x.build(b)
	x.src = ""
}

// scan walks the characters of the window from the end of the blocks built, while the offset is below
// off and the position below pos, and returns the boundary and the position where it stops. A
// character that the stream has not decided yet and that starts before off ends at or past off: the
// parse reads at boundaries only and has examined it whole.
func (s *streamInput) scan(off, pos int) (int, int) {
	i, n := s.index.from+s.index.next, s.index.chars
	for i < off && n < pos {
		b := s.bs[i-s.base:]
		size := 1
		if b[0] >= utf8.RuneSelf {
			if !s.eof && !utf8.FullRune(b) {
				return off, n + 1
			}
			_, size = utf8.DecodeRune(b)
		}
		i += size
		n++
	}
	return i, n
}

// streamConvert returns the position in code points of the offset off of the stream, in the input
// before the streaming repetition or at or after the floor of the conversions: the number of
// characters that start before it, each byte that is not part of a valid UTF-8 sequence counting as
// one, as decoding counts them. An offset past the input counts the end of the input as the unit at
// its position. It takes constant time: an offset of a block not yet decided counts from the end of
// the blocks before it. A conversion for an observer counts no block toward the memory of the parse.
func (p *Parser) streamConvert(off int, observer bool) int {
	s := p.Stream
	if end := s.loaded(); off > end {
		return p.streamConvert(end, observer) + off - end
	}
	if off <= s.ascii {
		return off
	}
	if off <= len(s.prefix.src) {
		return s.prefix.at(off)
	}
	if off < s.lineRef {
		panic(fatal{fmt.Errorf("internal error: the position of offset %d before the commit point %d", off, s.lineRef)})
	}
	s.extend(off)
	x := &s.index
	if !observer {
		x.needed = max(x.needed, off>>posBlockBits+1)
	}
	if rel := off - x.from; rel>>posBlockBits < len(x.counts) {
		return x.at(rel)
	}
	_, n := s.scan(off, maxInputUnits+1)
	return n
}

// segment is posIndex.segment for the offset off of the window, from the floor of the conversions on.
// ok is false where the index holds no block of off, and in a block that no conversion of the parse has
// needed: an observer can have built it, and the run would then answer its offsets uncounted.
func (s *streamInput) segment(off int) (first, last int, ok bool) {
	x := &s.index
	rel := off - x.from
	if !x.started || rel < 0 || rel>>posBlockBits >= len(x.counts) || off>>posBlockBits >= x.needed || off < s.lineRef {
		return 0, 0, false
	}
	first, last, ok = x.posIndex.segment(rel)
	return max(first+x.from, s.lineRef), last + x.from, ok
}

// streamOffset returns the offset of the position pos in code points of the stream, the inverse of
// streamConvert: a position past the input loaded is as far past its end; a position before the
// floor of the conversions has an offset before it.
func (p *Parser) streamOffset(pos int) int {
	s := p.Stream
	end := s.loaded()
	if pos <= s.ascii || s.ascii == end {
		return pos
	}
	x := &s.index
	s.extend(s.ascii)
	for pos >= x.chars {
		next := x.from + len(x.counts)<<posBlockBits
		if next > end {
			break
		}
		if s.extend(next); x.from+len(x.counts)<<posBlockBits == next {
			break
		}
	}
	var off int
	switch {
	case pos >= x.chars:
		n := 0
		if off, n = s.scan(end, pos); n < pos {
			// A position past the loaded input, as streamConvert counts it.
			return end + pos - n
		}
	case len(x.counts) == 0 || pos < int(x.counts[0]&posCountMask):
		return s.lineRef - 1
	default:
		off = x.from + x.find(pos)
	}
	if off < s.lineRef {
		return s.lineRef - 1
	}
	x.needed = max(x.needed, off>>posBlockBits+1)
	return off
}

// indexBytes returns the storage of the position index of a stream that counts toward the memory of
// its parse: the blocks from the one before the last commit point, whose input the stream keeps,
// through the last that the parse has needed, and the copy of the input before the repetition with
// its index.
func (s *streamInput) indexBytes() uint64 {
	n := uint64(len(s.prefix.src)) + s.prefix.bytes()
	if from := max(s.index.first, max(s.textFloor-1, 0)>>posBlockBits); s.index.needed > from {
		n += uint64(s.index.needed-from) * posBlockBytes
	}
	return n
}
