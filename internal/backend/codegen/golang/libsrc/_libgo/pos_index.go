package libgo

import (
	"math/bits"
	"sort"
	"unicode/utf8"
)

// A parse reads its input in place: the parser's position, its marks, memo keys and records hold
// offsets, the byte offsets of the input string. In the Bytes unit an offset is the position. In
// code points the position of an offset is the number of characters before it, each byte that is not
// part of a valid UTF-8 sequence counting as one character, as decoding counts it; a parse converts
// offsets to positions where it reports them (nodes, errors, action ranges) through a posIndex.

// posBlockBits is the log2 of the bytes of a block of the index.
const (
	posBlockBits = 6
	posBlock     = 1 << posBlockBits
)

// The flags of a block of the index.
const (
	// posASCII marks a block of ASCII bytes only; its characters are its bytes.
	posASCII = 1 << iota
	// posInvalid marks a block in which a character starts that decodes as an invalid byte.
	posInvalid
)

// posSkipShift is the shift of the number of bytes (0 to 3) at the start of a block that belong to
// the character that starts in the block before, in the block's flags.
const posSkipShift = 2

// posIndex converts the offsets of a UTF-8 input to positions in code points and back. It is built
// on demand, block by block from the start, up to the highest offset converted so far: a parse that
// converts nothing builds nothing.
type posIndex struct {
	src string
	// counts[b] is the number of characters that start before the offset b*posBlock, for each block
	// b built; flags[b] holds the block's flags.
	counts []int32
	flags  []uint8
	// next is the first character boundary at or after the end of the blocks built, and chars the
	// number of characters that start before it.
	next  int
	chars int
	// ascii is the end of the blocks at the start of the input that are all ASCII, len(src)+1 once
	// the whole input is built and ASCII: every offset below it is its own position. It stays 0
	// without the ASCII prefix (posASCIIPrefix).
	ascii int
	// curOff and curPos are the offset and the position of the last conversion in a block of valid
	// UTF-8 (posCursor): a conversion at or after curOff and less than a block past it counts the
	// characters from there instead of from the start of its block. A parse that builds a tree
	// converts mostly at its frontier, so that most of its conversions count a few bytes, and a
	// node that starts where the one before it ended takes the position of that end as it is.
	curOff, curPos int
}

// reset makes x the index of src, built for no block, keeping its storage.
func (x *posIndex) reset(src string) {
	x.src, x.counts, x.flags, x.next, x.chars, x.ascii = src, x.counts[:0], x.flags[:0], 0, 0, 0
	x.curOff, x.curPos = 0, 0
}

// keep returns the empty index that the next parse starts with: the storage of x's blocks if it fits
// the budget b, which needs no clearing, and none otherwise.
func (x *posIndex) keep(b *keepBudget) posIndex {
	counts, flags := x.counts[:0], x.flags[:0]
	if !b.keep(uint64(cap(counts))*4 + uint64(cap(flags))) {
		counts, flags = nil, nil
	}
	return posIndex{counts: counts, flags: flags}
}

// bytes returns the storage of the blocks built, counted toward the memory of the parse: by their
// number, so that the count does not depend on the storage that an earlier parse left.
func (x *posIndex) bytes() uint64 {
	return uint64(len(x.counts)) * 5
}

// builtThrough reports whether the blocks are built through the offset off.
func (x *posIndex) builtThrough(off int) bool {
	return off>>posBlockBits < len(x.counts)
}

// build builds the blocks through the one of the offset off (off < len(src)) and posAhead blocks
// after it, as far as the input goes.
func (x *posIndex) build(off int) {
	nblocks := (len(x.src) + posBlock - 1) >> posBlockBits
	target := min(nblocks, off>>posBlockBits+1+posAhead)
	s := x.src
	for b := len(x.counts); b < target; b++ {
		start := b << posBlockBits
		end := min(start+posBlock, len(s))
		skip := x.next - start
		x.counts = append(x.counts, int32(x.chars))
		var flags uint8
		if skip == 0 && asciiRun(s[start:end]) {
			flags = posASCII
			x.chars += end - start
			x.next = end
		} else {
			for x.next < end {
				c := s[x.next]
				if c < utf8.RuneSelf {
					x.next++
				} else {
					r, size := utf8.DecodeRuneInString(s[x.next:])
					if r == utf8.RuneError && size == 1 {
						flags |= posInvalid
					}
					x.next += size
				}
				x.chars++
			}
		}
		x.flags = append(x.flags, flags|uint8(skip)<<posSkipShift)
		if posASCIIPrefix && flags == posASCII && x.ascii == start {
			x.ascii = end
		}
	}
	if posASCIIPrefix && len(x.counts) == nblocks && x.ascii == len(s) {
		x.ascii = len(s) + 1
	}
}

// asciiRun reports whether every byte of s is ASCII, a word at a time.
func asciiRun(s string) bool {
	i := 0
	for ; i+8 <= len(s); i += 8 {
		w := uint64(s[i]) | uint64(s[i+1])<<8 | uint64(s[i+2])<<16 | uint64(s[i+3])<<24 |
			uint64(s[i+4])<<32 | uint64(s[i+5])<<40 | uint64(s[i+6])<<48 | uint64(s[i+7])<<56
		if w&0x8080808080808080 != 0 {
			return false
		}
	}
	for ; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// leadBytes returns the number of bytes of s that are not UTF-8 continuation bytes (0x80–0xBF), a word
// at a time: in valid UTF-8, the number of characters that start in s.
func leadBytes(s string) int {
	n := len(s)
	i := 0
	for ; i+8 <= len(s); i += 8 {
		w := uint64(s[i]) | uint64(s[i+1])<<8 | uint64(s[i+2])<<16 | uint64(s[i+3])<<24 |
			uint64(s[i+4])<<32 | uint64(s[i+5])<<40 | uint64(s[i+6])<<48 | uint64(s[i+7])<<56
		// A continuation byte has its high bit set and the bit below it clear; the shift moves
		// each byte's bit 6 to its bit 7, and the mask drops the bits that cross into the next byte.
		n -= bits.OnesCount64(w &^ (w << 1) & 0x8080808080808080)
	}
	for ; i < len(s); i++ {
		if s[i]&0xC0 == 0x80 {
			n--
		}
	}
	return n
}

// position returns the position of the offset off, a character boundary of the input or its end.
func (x *posIndex) position(off int) int {
	if off < x.ascii {
		return off
	}
	if off >= len(x.src) {
		x.build(len(x.src) - 1)
		return x.chars
	}
	if !x.builtThrough(off) {
		x.build(off)
	}
	b := off >> posBlockBits
	f := x.flags[b]
	if posCursor && f&posInvalid == 0 && off >= x.curOff && off-x.curOff < posBlock &&
		x.flags[x.curOff>>posBlockBits]&posInvalid == 0 {
		// The blocks of the cursor and of off, the same or adjacent, hold valid UTF-8 only, so
		// the characters between them are the lead bytes between them.
		n := x.curPos + leadBytes(x.src[x.curOff:off])
		x.curOff, x.curPos = off, n
		return n
	}
	start := b << posBlockBits
	n := int(x.counts[b])
	switch {
	case f&posASCII != 0:
		n += off - start
	case f&posInvalid == 0:
		// In valid UTF-8 every byte that is not a continuation byte starts a character; the bytes
		// before the block's first boundary are continuation bytes.
		n += leadBytes(x.src[start:off])
	default:
		for i := start + int(f>>posSkipShift); i < off; n++ {
			_, size := utf8.DecodeRuneInString(x.src[i:])
			i += size
		}
		return n
	}
	x.curOff, x.curPos = off, n
	return n
}

// offset returns the offset of the position pos, at most the number of characters of the input.
func (x *posIndex) offset(pos int) int {
	if pos < x.ascii {
		return pos
	}
	for x.chars <= pos && len(x.counts) < (len(x.src)+posBlock-1)>>posBlockBits {
		x.build(x.next)
	}
	if pos >= x.chars {
		return len(x.src)
	}
	// The block in which the character pos starts: the last whose count is at most pos.
	b := sort.Search(len(x.counts), func(i int) bool { return int(x.counts[i]) > pos }) - 1
	start := b << posBlockBits
	n := int(x.counts[b])
	f := x.flags[b]
	if f&posASCII != 0 {
		return start + pos - n
	}
	i := start + int(f>>posSkipShift)
	for n < pos {
		if c := x.src[i]; c < utf8.RuneSelf {
			i++
		} else {
			_, size := utf8.DecodeRuneInString(x.src[i:])
			i += size
		}
		n++
	}
	return i
}

// valid reports whether the input in [start, end) is valid UTF-8, so that its text is the slice of
// the input.
func (x *posIndex) valid(start, end int) bool {
	if end <= x.ascii || start == end {
		return true
	}
	if !x.builtThrough(end - 1) {
		x.build(end - 1)
	}
	for b := start >> posBlockBits; b <= (end-1)>>posBlockBits; b++ {
		if x.flags[b]&posInvalid != 0 {
			return utf8.ValidString(x.src[start:end])
		}
	}
	return true
}
