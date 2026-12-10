package state

import (
	"sort"
	"unicode/utf8"
)

// charPosStride is the number of characters between the blocks of a charPositions table.
const charPosStride = 256

// charPositions converts the byte offsets of a source into character positions (the positions of the
// code-point unit). A parse works on byte offsets in one window; a position is published only when it
// is read, through this converter, which is built on the first published position: an ASCII source is
// its own position (no table), and any other keeps a block every charPosStride characters, the byte
// offset and the position of the block's first character. A character is what utf8.DecodeRuneInString
// takes, so an invalid byte is a character of its own, as in the code-point unit.
type charPositions struct {
	src    string
	ascii  bool
	blocks []charBlock
}

// charBlock is the byte offset and the character position of one block of a charPositions table.
type charBlock struct{ off, pos int }

// newCharPositions returns the converter of s. The table is not built until a position is converted.
func newCharPositions(s string) *charPositions {
	return &charPositions{src: s}
}

// build scans the source once, recording a block every charPosStride characters.
func (c *charPositions) build() {
	c.ascii = true
	for i := 0; i < len(c.src); i++ {
		if c.src[i] >= utf8.RuneSelf {
			c.ascii = false
			break
		}
	}
	if c.ascii {
		return
	}
	pos := 0
	for off := 0; off < len(c.src); {
		if pos%charPosStride == 0 {
			c.blocks = append(c.blocks, charBlock{off: off, pos: pos})
		}
		_, size := utf8.DecodeRuneInString(c.src[off:])
		off += size
		pos++
	}
}

// positionOf returns the character position of the byte offset off, a character boundary of the source
// or its end (an offset past the end is the number of characters). It is the identity on an ASCII source.
func (c *charPositions) positionOf(off int) int {
	if c.blocks == nil && !c.ascii {
		c.build()
	}
	if off <= 0 {
		return 0
	}
	if off >= len(c.src) {
		off = len(c.src)
	}
	if c.ascii {
		return off
	}
	// The last block that starts at or before off.
	k := sort.Search(len(c.blocks), func(i int) bool { return c.blocks[i].off > off }) - 1
	b := c.blocks[k]
	pos, o := b.pos, b.off
	for o < off {
		_, size := utf8.DecodeRuneInString(c.src[o:])
		o += size
		pos++
	}
	return pos
}
