package state

import (
	"unicode/utf8"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// PrefixByteOffset translates a successful cursor, a count of the parse's unit (characters in
// CodePoints, bytes in Bytes), to the byte endpoint in the original source. Malformed UTF-8 counts one
// unit per invalid byte, as the decoder does, and the conversion counts nothing and retains no index.
func (in *Input) PrefixByteOffset(source string, end int) int {
	if in.Unit == input.Bytes {
		return min(end, len(source))
	}
	off := 0
	for range end {
		if off >= len(source) {
			break
		}
		_, size := utf8.DecodeRuneInString(source[off:])
		off += size
	}
	return off
}
