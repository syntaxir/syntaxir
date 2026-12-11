package state

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// detachedText materializes input that cannot supply an original-source substring. Its local
// builder owns the output; input/scratch reuse cannot mutate a returned string. Making the text
// counts no compute unit (the text of a node in a stream counts its event where the action expression asks for
// it, RangeText); the memory of the text is charged before it is made.
func (in *Input) detachedText(start, end int) string {
	var out strings.Builder
	src := in.Bs[start:end]
	if in.Unit == input.Bytes {
		in.Control.chargeValueBytes(len(src))
		out.Grow(len(src))
		out.Write(src)
		return out.String()
	}
	size := 0
	for i := 0; i < len(src); {
		r, n := utf8.DecodeRune(src[i:])
		size = CheckedTextSize(size, utf8.RuneLen(r))
		i += n
	}
	in.Control.chargeValueBytes(size)
	out.Grow(size)
	for i := 0; i < len(src); {
		r, n := utf8.DecodeRune(src[i:])
		out.WriteRune(r)
		i += n
	}
	return out.String()
}

// CheckedTextSize prevents sizing overflow before allocating output storage.
func CheckedTextSize(size, width int) int {
	if size < 0 || width < 0 || size > int(^uint(0)>>1)-width {
		panic(Fatal{Err: fmt.Errorf("input text exceeds maximum string size")})
	}
	return size + width
}
