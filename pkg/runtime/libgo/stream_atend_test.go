package libgo

import (
	"bufio"
	"strings"
	"testing"
	"testing/iotest"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// The end test of a stream in code points examines the character at the position, so it reads the
// character whole before it answers, as a decoding read does; in Bytes it reads one byte. A reader that
// delivers one byte at a time shows what the test read.
func TestStreamAtEndReadsTheCharacter(t *testing.T) {
	for _, c := range []struct {
		unit   sxirinput.PositionUnit
		in     string
		loaded int
	}{
		{sxirinput.CodePoints, "é", 2},
		{sxirinput.CodePoints, "😀x", 4},
		{sxirinput.CodePoints, "\xc3x", 2}, // the byte after a lead byte that does not continue it decides it
		{sxirinput.CodePoints, "\xc3", 1},  // the end of the input decides an incomplete character
		{sxirinput.CodePoints, "a", 1},
		{sxirinput.Bytes, "é", 1},
	} {
		r := bufio.NewReaderSize(iotest.OneByteReader(strings.NewReader(c.in)), 16)
		p := &Parser{unit: c.unit, Stream: &streamInput{reader: r}}
		if p.streamAtEnd() {
			t.Errorf("%q: at the end at 0", c.in)
		}
		if got := p.Stream.loaded(); got != c.loaded {
			t.Errorf("%q in %v: the end test read %d bytes, want %d", c.in, c.unit, got, c.loaded)
		}
	}
}
