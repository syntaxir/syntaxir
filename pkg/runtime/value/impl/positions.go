package valueimpl

import (
	"fmt"
	"math/bits"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"unicode/utf8"
	"unsafe"
)

// PositionsStride is the number of characters between the blocks of a Positions table.
const PositionsStride = 256

// ByteIndexBlock is the number of bytes that a ByteIndex block covers.
const ByteIndexBlock = 64

// Positions converts the byte offsets of one parse result into the character positions of the
// code-point unit. A result holds one Positions when its parse counts characters, and none under
// the byte unit. The source is an immutable copy taken when the result is published, so a later
// edit of a Document cannot change the conversion of an old result. The table is built on the
// first conversion, under a sync.Once, so concurrent reads of one result are safe.
type Positions struct {
	once   sync.Once
	src    string
	ascii  bool
	blocks []PositionBlock
	built  atomic.Bool // set once the table is built, after blocks and ascii are set
	// origin is the byte offset of src[0] and chars the number of characters before it. A batch
	// converter has origin 0 and chars 0; a stream's converter covers the window that is live from
	// its base, whose characters before the base the stream counted when it discarded them.
	origin, chars int
	// units is the number of characters in src (the window's own, not counting chars).
	units int
	// index converts the offsets below origin (ByteIndex). It is a snapshot of the index of the stream:
	// the blocks it holds never change once they are full, and a conversion reads only the offsets
	// below its End.
	index ByteIndex
}

// PositionBlock is the byte offset and the character position of the first character of a block.
type PositionBlock struct{ Off, Pos int }

// ByteIndex converts the byte offsets below a window of a stream without the bytes: for each block of
// ByteIndexBlock bytes from offset 0, the number of characters before the block (Counts) and a bit for
// each byte of the block that starts a character (Starts, bit i for the byte at the block start plus i).
// The position of an offset off below End is Counts of its block plus the bits of the block below off.
// Chars is the number of characters below End, and End the number of bytes indexed.
type ByteIndex struct {
	Counts []int32
	Starts []uint64
	// First is the number of the block of Counts[0]: the blocks below it are freed (FreeBelow).
	First int
	Chars int
	End   int
}

// Bytes returns the bytes that the index holds, for the memory budget: 12 bytes per block of 64 bytes,
// by capacity, which is the memory the slices hold (FreeBelow keeps the capacity within the window).
func (x *ByteIndex) Bytes() uint64 {
	return uint64(cap(x.Counts))*uint64(unsafe.Sizeof(int32(0))) + uint64(cap(x.Starts))*uint64(unsafe.Sizeof(uint64(0)))
}

// PositionOf returns the character position of the byte offset off, which must lie below End, and
// whether it does: the offset is one of the offsets that the index covers.
func (x *ByteIndex) PositionOf(off int) (int, bool) {
	if off < 0 || off >= x.End || off/ByteIndexBlock < x.First {
		return 0, false
	}
	k := off/ByteIndexBlock - x.First
	return int(x.Counts[k]) + bits.OnesCount64(x.Starts[k]&(uint64(1)<<(off%ByteIndexBlock)-1)), true
}

// FreeBelow frees the blocks that lie wholly below the byte offset off: the block that holds off
// stays, so every offset at or above off still converts. When the freed blocks are at least the live
// ones, the live blocks move to the front of the same arrays, so the arrays hold the live part and
// no more than the freed part besides; a converter that holds a copy (Clone) is not affected.
func (x *ByteIndex) FreeBelow(off int) {
	n := off/ByteIndexBlock - x.First
	if n <= 0 || n > len(x.Counts) {
		return
	}
	if live := len(x.Counts) - n; n >= live {
		x.Counts = x.Counts[:copy(x.Counts, x.Counts[n:])]
		x.Starts = x.Starts[:copy(x.Starts, x.Starts[n:])]
	} else {
		x.Counts = x.Counts[n:]
		x.Starts = x.Starts[n:]
	}
	x.First += n
}

// Clone returns a copy of the live blocks of the index, from its first kept block (FreeBelow) to the
// end, for a converter: a converter keeps every block it can convert, so a position at or above the
// first kept block converts, and one below it fails with the floor error.
func (x *ByteIndex) Clone() ByteIndex {
	return ByteIndex{
		Counts: slices.Clone(x.Counts),
		Starts: slices.Clone(x.Starts),
		First:  x.First,
		Chars:  x.Chars,
		End:    x.End,
	}
}

// Bytes returns the bytes of the table that the converter has built, for the memory budget: the
// blocks of a non-ASCII source, zero before the first conversion (the table is not built yet). The
// index of a stream is counted with the stream, not here.
func (c *Positions) Bytes() uint64 {
	if !c.built.Load() {
		return 0
	}
	return uint64(cap(c.blocks)) * uint64(unsafe.Sizeof(PositionBlock{}))
}

// NewPositions returns the converter of the source s, which must be valid in the sense of the
// code-point unit: an invalid byte is a character of its own, as utf8.DecodeRuneInString takes it.
func NewPositions(s string) *Positions { return &Positions{src: s} }

// NewPositionsAt returns the converter of the window s, which starts at the byte offset origin, after
// chars characters. Offsets before origin are below the watermark: they convert from index, the index of
// the stream below its window (ByteIndex), and an offset that index does not cover is an error.
func NewPositionsAt(origin, chars int, s string, index ByteIndex) *Positions {
	return &Positions{src: s, origin: origin, chars: chars, index: index.Clone()}
}

func (c *Positions) build() {
	defer c.built.Store(true)
	c.ascii = true
	for i := 0; i < len(c.src); i++ {
		if c.src[i] >= utf8.RuneSelf {
			c.ascii = false
			break
		}
	}
	if c.ascii {
		c.units = len(c.src)
		return
	}
	pos := 0
	for off := 0; off < len(c.src); {
		if pos%PositionsStride == 0 {
			c.blocks = append(c.blocks, PositionBlock{Off: off, Pos: pos})
		}
		_, size := utf8.DecodeRuneInString(c.src[off:])
		off += size
		pos++
	}
	c.units = pos
}

// Covers reports whether the character position pos lies within the source of the converter, that
// is, at or before its end: a position past it is not loaded, and OffsetOf would clamp it to the end.
func (c *Positions) Covers(pos int) bool {
	c.once.Do(c.build)
	return pos <= c.chars+c.units
}

// PositionOf returns the character position of the byte offset off, a character boundary of the
// source or its end (an offset past the end is the number of characters).
func (c *Positions) PositionOf(off int) int {
	c.once.Do(c.build)
	if off == 0 {
		return 0 // the start of the source is its first character, discarded or not
	}
	if off < c.origin {
		pos, ok := c.index.PositionOf(off)
		if !ok {
			panic(fmt.Sprintf("invalid bytecode: position of byte %d below the watermark %d, which the stream's index does not cover", off, c.origin))
		}
		return pos
	}
	off -= c.origin
	if off == 0 {
		return c.chars
	}
	if off >= len(c.src) {
		off = len(c.src)
	}
	if c.ascii {
		return c.chars + off
	}
	k := sort.Search(len(c.blocks), func(i int) bool { return c.blocks[i].Off > off }) - 1
	b := c.blocks[k]
	pos, o := b.Pos, b.Off
	for o < off {
		_, size := utf8.DecodeRuneInString(c.src[o:])
		o += size
		pos++
	}
	return c.chars + pos
}

// OffsetOf returns the byte offset of the character position pos, the inverse of PositionOf: the
// offset of the character at pos, or the end of the source when pos is past its last character.
func (c *Positions) OffsetOf(pos int) int {
	c.once.Do(c.build)
	pos -= c.chars
	if pos <= 0 {
		return c.origin
	}
	if c.ascii {
		return c.origin + min(pos, len(c.src))
	}
	k := sort.Search(len(c.blocks), func(i int) bool { return c.blocks[i].Pos > pos }) - 1
	b := c.blocks[k]
	off, n := b.Off, b.Pos
	for n < pos && off < len(c.src) {
		_, size := utf8.DecodeRuneInString(c.src[off:])
		off += size
		n++
	}
	return c.origin + off
}
