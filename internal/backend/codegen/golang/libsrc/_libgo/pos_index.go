package libgo

import (
	"math/bits"
	"sort"
	"unicode/utf8"
)

// A parse reads its input in place: the parser's position, its marks, memo keys and records hold
// offsets, the byte offsets of the input string. In the Bytes unit an offset is the position. In
// code points the position of an offset is the number of characters before it, each byte at which no
// well-formed UTF-8 sequence starts counting as one character, as decoding counts it; a parse converts
// offsets to positions where it reports them (nodes, errors, action ranges) through a posIndex.

// posBlockBits is the log2 of the bytes of a block of the index.
const (
	posBlockBits = 6
	posBlock     = 1 << posBlockBits
)

// posInvalid is the bit of a block's count that marks the block invalid: a character that starts in
// it is ill formed. posCountMask keeps the count. Inputs are shorter than 2^31 bytes (record 088), so
// a count fits in the bits below the flag.
const (
	posInvalid   = 1 << 31
	posCountMask = posInvalid - 1
)

// posBlockBytes is the storage of a block of the index: a 4-byte count and an 8-byte mask.
const posBlockBytes = 12

// posIndex converts the offsets of a UTF-8 input to positions in code points and back, in constant
// time per conversion. For each block b of the offsets [64b, 64b+64) it keeps the number of
// characters that start before the block (counts, with the invalid flag in the top bit) and a mask of
// the offsets of the block at which a character starts (starts). The position of an offset is the
// count of its block plus the population count of the mask below it. The end of the input lies in
// the block of its offset, which holds no input when the length is a multiple of the block.
//
// It is built on demand, block by block from the start, through the block of the offset that a
// conversion needs and no further. A conversion of the parse raises the counted bound (counted), the
// blocks that the memory of the parse counts; a conversion for an observer (observedPosition) builds
// what it needs and leaves the bound alone, so that observing a parse does not change its count.
type posIndex struct {
	src    string
	counts []uint32
	starts []uint64
	// next is the first character boundary at or after the end of the blocks built, and chars the
	// number of characters that start before it.
	next  int
	chars int
	// counted is the number of blocks, from the first, that a conversion of the parse has needed.
	counted int
	// ascii is the end of the blocks under the counted bound that are all ASCII from the start of the
	// input, len(src)+1 once the bound covers its end too: every offset below it is its own position.
	// It stays 0 without the ASCII prefix (posASCIIPrefix).
	ascii int
}

// reset makes x the index of src, built for no block, keeping its storage.
func (x *posIndex) reset(src string) {
	x.src, x.counts, x.starts = src, x.counts[:0], x.starts[:0]
	x.next, x.chars, x.counted, x.ascii = 0, 0, 0, 0
}

// keep returns the empty index that the next parse starts with: the storage of x's blocks if it fits
// the budget b, which needs no clearing, and none otherwise.
func (x *posIndex) keep(b *keepBudget) posIndex {
	counts, starts := x.counts[:0], x.starts[:0]
	if !b.keep(uint64(cap(counts))*4 + uint64(cap(starts))*8) {
		counts, starts = nil, nil
	}
	return posIndex{counts: counts, starts: starts}
}

// bytes returns the storage of the blocks that the parse's conversions have needed, counted toward
// the memory of the parse: by their number, so that the count does not depend on the storage that an
// earlier parse left or on the blocks built only for an observer.
func (x *posIndex) bytes() uint64 {
	return uint64(x.counted) * posBlockBytes
}

// lowBits returns the mask of the k lowest bits (0 <= k <= 64).
func lowBits(k int) uint64 {
	if k >= 64 {
		return ^uint64(0)
	}
	return 1<<uint(k) - 1
}

// load64 returns the eight bytes of s from i as a little-endian word, in one load.
func load64(s string, i int) uint64 {
	_ = s[i+7]
	return uint64(s[i]) | uint64(s[i+1])<<8 | uint64(s[i+2])<<16 | uint64(s[i+3])<<24 |
		uint64(s[i+4])<<32 | uint64(s[i+5])<<40 | uint64(s[i+6])<<48 | uint64(s[i+7])<<56
}

// highBits holds the high bit of each byte of a word, which only a byte that is not ASCII has set.
const highBits = 0x8080808080808080

// leadMask returns the mask of the bytes of s[start:end] (end-start <= 64) that are not continuation
// bytes (0x80–0xBF), bit i for the byte start+i, eight bytes at a time.
func leadMask(s string, start, end int) uint64 {
	var m uint64
	i := start
	for ; i+8 <= end; i += 8 {
		w := load64(s, i)
		// Bit 7 of each byte of cont is set for a continuation byte: its high bit set and bit 6
		// clear. The multiply gathers the eight bits into the top byte, the byte k's into bit 56+k.
		cont := (w &^ (w << 1)) & highBits
		g := ((cont >> 7) * 0x0102040810204080) >> 56
		m |= (^g & 0xFF) << uint(i-start)
	}
	for ; i < end; i++ {
		if s[i]&0xC0 != 0x80 {
			m |= 1 << uint(i-start)
		}
	}
	return m
}

// build builds the blocks through the block b, at most the block of the end of the input.
func (x *posIndex) build(b int) {
	s := x.src
	n := len(s)
	for k := len(x.counts); k <= b; k++ {
		start := k << posBlockBits
		end := min(start+posBlock, n)
		count := uint32(x.chars)
		var mask uint64
		if i := x.next; i < end {
			if i == start && asciiRun(s[start:end]) {
				mask, x.next = lowBits(end-start), end
			} else {
				valid := true
				if mask, x.next, valid = startMask(s, start, i, end); !valid {
					count |= posInvalid
				}
			}
			x.chars += bits.OnesCount64(mask)
		}
		x.counts = append(x.counts, count)
		x.starts = append(x.starts, mask)
	}
}

// startMask returns the mask of the offsets of the block [start, end) of s at which a character
// starts, as decoding from the character boundary i of the block on finds them, the first boundary at
// or after end, and whether every one of these characters is well formed. The bytes before i belong
// to a character of the block before. Every byte from i on starts a character except the bytes after
// the first of a well-formed sequence, so the walk skips ASCII a word at a time and clears those
// bytes for each other character.
func startMask(s string, start, i, end int) (mask uint64, next int, valid bool) {
	mask, valid = lowBits(end-start)&^lowBits(i-start), true
	for i < end {
		if i+8 <= len(s) {
			w := load64(s, i) & highBits
			if w == 0 {
				i += 8
				continue
			}
			i += bits.TrailingZeros64(w) >> 3
			if i >= end {
				break
			}
		} else if s[i] < utf8.RuneSelf {
			i++
			continue
		}
		size := runeSize(s, i)
		if size == 1 {
			valid = false
		}
		// The bytes past the block shift out: the next block starts after them.
		mask &^= lowBits(size-1) << uint(i+1-start)
		i += size
		next = i
	}
	return mask, max(next, end), valid
}

// runeSize returns the number of bytes of the character of s at i, whose first byte is not ASCII, as
// decoding takes it: that of a well-formed sequence, and 1 for a byte that starts none. It answers
// most sequences of two and three bytes from their lead alone, and leaves the leads whose second byte
// has a range of its own (E0, ED, F0 to F4), and the end of the input, to the decoder.
func runeSize(s string, i int) int {
	if i+2 < len(s) && s[i+1]&0xC0 == 0x80 {
		switch c := s[i]; {
		case 0xC2 <= c && c <= 0xDF:
			return 2
		case 0xE1 <= c && c <= 0xEF && c != 0xED && s[i+2]&0xC0 == 0x80:
			return 3
		}
	}
	_, size := utf8.DecodeRuneInString(s[i:])
	return size
}

// count makes the counted bound cover the block b, building it if needed, and extends the ASCII
// prefix over the blocks that the bound covers.
func (x *posIndex) count(b int) {
	if b >= len(x.counts) {
		x.build(b)
	}
	x.counted = max(x.counted, b+1)
	if !posASCIIPrefix {
		return
	}
	n := len(x.src)
	for x.ascii <= n && x.ascii>>posBlockBits < x.counted {
		k := x.ascii >> posBlockBits
		end := min(x.ascii+posBlock, n)
		// All ASCII: valid, a character at every byte, and none carried out of the block by its last
		// byte, the one lead whose continuation bytes could lie past the mask. The empty block of
		// the end holds nothing.
		if end > x.ascii && (x.counts[k]&posInvalid != 0 || x.starts[k] != lowBits(end-x.ascii) || x.src[end-1] >= utf8.RuneSelf) {
			return
		}
		x.ascii = end
		if end == n && n>>posBlockBits < x.counted {
			x.ascii = n + 1
		}
	}
}

// position returns the position of the offset off (off <= len(src)), a conversion of the parse. The
// start of the input is position 0 of any input, so its conversion needs no block, and offset agrees.
func (x *posIndex) position(off int) int {
	if off == 0 {
		return 0
	}
	if b := off >> posBlockBits; b >= x.counted {
		x.count(b)
	}
	return x.at(off)
}

// observedPosition is position for an observer: it builds what it needs and counts nothing.
func (x *posIndex) observedPosition(off int) int {
	if b := off >> posBlockBits; b >= len(x.counts) {
		x.build(b)
	}
	return x.at(off)
}

// at returns the position of the offset off, whose block is built: the count of the block without
// its flag plus the characters that start in it before off.
func (x *posIndex) at(off int) int {
	b := off >> posBlockBits
	return int(x.counts[b]&posCountMask) + bits.OnesCount64(x.starts[b]&(1<<uint(off&(posBlock-1))-1))
}

// segment returns the offsets [first, last] around the offset off, whose block is built, at each of
// which a character of the block starts: all but the last are one byte long, so the position of
// every one is its distance from off away from the position of off. ok is false when no character
// starts at off (the end of the input).
func (x *posIndex) segment(off int) (first, last int, ok bool) {
	return maskSegment(x.starts[off>>posBlockBits], off)
}

// maskSegment is segment for the mask m of the block of off.
func maskSegment(m uint64, off int) (first, last int, ok bool) {
	k := uint(off & (posBlock - 1))
	up := bits.TrailingZeros64(^(m >> k))
	if up == 0 {
		return 0, 0, false
	}
	return off + 1 - bits.LeadingZeros64(^(m << (posBlock - 1 - k))), off + up - 1, true
}

// ensure makes the counted bound cover the block of the offset off (off <= len(src)), for a use of
// the parse that reads a block without converting.
func (x *posIndex) ensure(off int) {
	if b := off >> posBlockBits; b >= x.counted {
		x.count(b)
	}
}

// offset returns the offset of the position pos, at most the number of characters of the input: a
// binary search of the counts, then the select of the character in the block's mask. It counts the
// blocks through the one it finds, every block for a position at or past the end.
func (x *posIndex) offset(pos int) int {
	if pos == 0 || pos < x.ascii {
		return pos
	}
	last := len(x.src) >> posBlockBits
	for x.chars <= pos && len(x.counts) <= last {
		x.build(len(x.counts))
	}
	if pos >= x.chars {
		x.ensure(len(x.src))
		return len(x.src)
	}
	off := x.find(pos)
	x.ensure(off)
	return off
}

// find returns the offset of the character at the position pos, which starts in a block built.
func (x *posIndex) find(pos int) int {
	// The block in which the character starts: the last whose count is at most pos.
	b := sort.Search(len(x.counts), func(i int) bool { return int(x.counts[i]&posCountMask) > pos }) - 1
	return b<<posBlockBits + selectBit(x.starts[b], pos-int(x.counts[b]&posCountMask))
}

// selectBit returns the index of the bit of m that has k set bits below it, k less than the number of
// bits set, halving the word that holds it.
func selectBit(m uint64, k int) int {
	i := 0
	for w := posBlock / 2; w > 0; w /= 2 {
		if n := bits.OnesCount64(m & lowBits(w)); k >= n {
			k -= n
			m >>= uint(w)
			i += w
		}
	}
	return i
}

// valid reports whether the input in [start, end) is valid UTF-8, so that its text is the slice of
// the input, from the invalid flags of the blocks in which its characters start.
func (x *posIndex) valid(start, end int) bool {
	if end <= x.ascii || start == end {
		return true
	}
	x.ensure(end - 1)
	for b := start >> posBlockBits; b <= (end-1)>>posBlockBits; b++ {
		if x.counts[b]&posInvalid != 0 {
			return utf8.ValidString(x.src[start:end])
		}
	}
	return true
}

// firstStart returns the first offset of the block of the offset off at which a character starts, or
// off itself when none starts in the block before it. The counted bound covers the block.
func (x *posIndex) firstStart(off int) int {
	b := off >> posBlockBits
	m := x.starts[b] & (1<<uint(off&(posBlock-1)) - 1)
	if m == 0 {
		return off
	}
	return b<<posBlockBits + bits.TrailingZeros64(m)
}

// asciiRun reports whether every byte of s is ASCII. It tests a whole block at once, and a shorter
// run a word at a time.
func asciiRun(s string) bool {
	if len(s) == posBlock {
		return (load64(s, 0)|load64(s, 8)|load64(s, 16)|load64(s, 24)|
			load64(s, 32)|load64(s, 40)|load64(s, 48)|load64(s, 56))&highBits == 0
	}
	i := 0
	for ; i+8 <= len(s); i += 8 {
		if load64(s, i)&highBits != 0 {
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
