package ref

import "unicode/utf8"

// The reference model of the input that grammar code reads (the operations of the Flow dialect that
// match the input, design 065): a text in UTF-8, read at an offset in bytes, which is how the Go
// target reads its input in either position unit. A byte that does not begin a valid encoding reads
// as U+FFFD of size 1. The range of a value is in positions, which Position converts an offset to.

// Input is the input of a parse, as UTF-8.
type Input struct{ text string }

// NewInput returns the model of the input text.
func NewInput(text string) *Input { return &Input{text: text} }

// Len returns the length of the input in bytes.
func (in *Input) Len() int { return len(in.text) }

// At returns the code point at the offset pos, its size in bytes and whether there is one: false at
// or past the end.
func (in *Input) At(pos int) (r rune, size int, ok bool) {
	if pos < 0 || pos >= len(in.text) {
		return 0, 0, false
	}
	r, size = utf8.DecodeRuneInString(in.text[pos:])
	return r, size, true
}

// Within reports whether [start, end) is a range of offsets of the input.
func (in *Input) Within(start, end int) bool {
	return 0 <= start && start <= end && end <= len(in.text)
}

// Slice returns the input from the offset start to the offset end, which Within admits.
func (in *Input) Slice(start, end int) string { return in.text[start:end] }

// Position returns the position, in code points, of the offset off: the number of code points before
// it. An offset past the end lies as far past the position of the end.
func (in *Input) Position(off int) int {
	if off > len(in.text) {
		return utf8.RuneCountInString(in.text) + off - len(in.text)
	}
	return utf8.RuneCountInString(in.text[:max(off, 0)])
}

// HasPrefix reports whether the input at the offset pos begins with lit; with fold, each ASCII letter of
// the input matches either case of the same letter of lit.
func (in *Input) HasPrefix(pos int, lit string, fold bool) bool {
	_, ok := in.MatchPrefix(pos, lit, fold)
	return ok
}

// MatchPrefix is HasPrefix that also returns the offset where the match ends: a code point of lit
// matches one of the input, whose size may differ (an invalid byte matches U+FFFD).
func (in *Input) MatchPrefix(pos int, lit string, fold bool) (end int, ok bool) {
	for _, r := range lit {
		c, size, ok := in.At(pos)
		if !ok || c != r && !(fold && lower(c) == lower(r)) {
			return 0, false
		}
		pos += size
	}
	return pos, true
}

func lower(r rune) rune {
	if 'A' <= r && r <= 'Z' {
		return r + ('a' - 'A')
	}
	return r
}

// Ranges is a character class: inclusive ranges of code points, or with Negated every code point
// outside them.
type Ranges struct {
	Ranges  [][2]rune
	Negated bool
}

// Contains reports whether the code point r is in the class.
func (c Ranges) Contains(r rune) bool {
	in := false
	for _, x := range c.Ranges {
		if x[0] <= r && r <= x[1] {
			in = true
			break
		}
	}
	return in != c.Negated
}

// MatchClass reports whether the code point at the offset pos is in the class c.
func (in *Input) MatchClass(pos int, c Ranges) bool {
	r, _, ok := in.At(pos)
	return ok && c.Contains(r)
}

// Anchors of positions.
const (
	BeginInput = iota
	EndInput
	BeginLine
	EndLine
)

// AtAnchor reports whether the offset pos is at the anchor: the beginning or the end of the input, the beginning of a
// line (the beginning of the input or after a line feed) or the end of one (the end of the input or
// before a line feed or a carriage return).
func (in *Input) AtAnchor(pos, anchor int) bool {
	switch anchor {
	case BeginInput:
		return pos == 0
	case EndInput:
		return pos == len(in.text)
	case BeginLine:
		return pos == 0 || 0 < pos && pos <= len(in.text) && in.text[pos-1] == '\n'
	default:
		r, _, ok := in.At(pos)
		return !ok || r == '\n' || r == '\r'
	}
}
