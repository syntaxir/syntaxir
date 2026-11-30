//go:build !sxir_reference_input_preparation

package libgo

import "unicode/utf8"

// prepareCodePoints decodes s into rs, which holds its code points, writes the byte offset of each
// into offs unless offs is nil, with offs[len(rs)] = len(s), and reports whether s is valid UTF-8 (a
// U+FFFD that decodes from three bytes is valid). It reads s once. The reference build
// (sxir_reference_input_preparation) decodes, checks validity and builds the offsets in three passes.
func prepareCodePoints(s string, rs []rune, offs []int32) (valid bool) {
	// An input with as many code points as bytes is mostly all ASCII, which widens byte by byte.
	if asciiPreparation && len(rs) == len(s) && widenASCII(s, rs, offs) {
		return true
	}
	valid = true
	i := 0
	for off, r := range s {
		if r == utf8.RuneError && valid {
			if _, size := utf8.DecodeRuneInString(s[off:]); size == 1 {
				valid = false
			}
		}
		rs[i] = r
		if offs != nil {
			offs[i] = int32(off)
		}
		i++
	}
	if offs != nil {
		offs[i] = int32(len(s))
	}
	return valid
}

// widenASCII is prepareCodePoints for an input s of as many code points as bytes, rs of len(s): if
// every byte of s is ASCII, it writes the bytes as code points and their offsets and reports true;
// otherwise it reports false, and what it wrote is to be overwritten. A string of as many code points
// as bytes can hold invalid bytes, which decode to U+FFFD one by one, so the bytes are checked.
func widenASCII(s string, rs []rune, offs []int32) bool {
	rs = rs[:len(s)]
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= utf8.RuneSelf {
			return false
		}
		rs[i] = rune(c)
	}
	if offs != nil {
		offs = offs[:len(s)+1]
		for i := range offs {
			offs[i] = int32(i)
		}
	}
	return true
}
