package state

import (
	"fmt"
	"unicode/utf8"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// indexTo extends the byte index of a stream under the code-point unit over the window bytes [Base,
// keep), before the window drops them. The index keeps, for each block of valueimpl.ByteIndexBlock
// bytes from offset 0, the characters before the block and the bytes that start a character, so a
// position below the base converts exactly with no bytes (valueimpl.ByteIndex). The bytes are decoded
// as the converter of the window decodes them, and keep is a character start (charStart), so no
// character crosses it.
func (in *Input) indexTo(keep int) {
	x := &in.index
	if x.End != in.Base || x.Chars != in.BaseChars {
		panic(Fatal{Err: fmt.Errorf("invalid bytecode: the byte index ends at %d with %d characters, not at the base %d with %d", x.End, x.Chars, in.Base, in.BaseChars)})
	}
	for off := in.Base; off < keep; {
		k := off/valueimpl.ByteIndexBlock - x.First
		if k == len(x.Starts) {
			x.Counts = append(x.Counts, int32(x.Chars))
			x.Starts = append(x.Starts, 0)
		}
		x.Starts[k] |= 1 << (off % valueimpl.ByteIndexBlock)
		_, size := utf8.DecodeRune(in.Bs[off-in.Base:])
		x.Chars++
		off += size
	}
	x.End = keep
}
