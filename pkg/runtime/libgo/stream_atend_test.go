package libgo

import (
	"bufio"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// The end test of a stream in code points examines the character at the position, so it reads the
// character whole before it answers, as a decoding read does; in Bytes it reads one byte. A reader that
// delivers one byte at a time (chunk 0) shows what the test read; one that delivers chunk bytes at a
// time splits a character across two reads.
func TestStreamAtEndReadsTheCharacter(t *testing.T) {
	for _, c := range []struct {
		unit   sxirinput.PositionUnit
		in     string
		chunk  int
		loaded int
	}{
		{sxirinput.CodePoints, "é", 0, 2},
		{sxirinput.CodePoints, "日x", 0, 3},
		{sxirinput.CodePoints, "😀x", 0, 4},
		{sxirinput.CodePoints, "日", 2, 3},     // the character straddles the end of the first read
		{sxirinput.CodePoints, "😀", 3, 4},     // the last byte comes from the second read
		{sxirinput.CodePoints, "日x", 2, 4},    // the second read delivers the rest of the character and more
		{sxirinput.CodePoints, "\xc3x", 0, 2}, // the byte after a lead byte that does not continue it decides it
		{sxirinput.CodePoints, "\xc3", 0, 1},  // the end of the input decides an incomplete character
		{sxirinput.CodePoints, "a", 0, 1},
		{sxirinput.Bytes, "é", 0, 1},
	} {
		var src io.Reader = iotest.OneByteReader(strings.NewReader(c.in))
		if c.chunk > 0 {
			src = &chunkReader{s: c.in, n: c.chunk}
		}
		r := bufio.NewReaderSize(src, 16)
		p := &Parser{unit: c.unit, Stream: &streamInput{reader: r}}
		if p.streamAtEnd() {
			t.Errorf("%q: at the end at 0", c.in)
		}
		if got := p.Stream.loaded(); got != c.loaded {
			t.Errorf("%q in %v by %d: the end test read %d bytes, want %d", c.in, c.unit, c.chunk, got, c.loaded)
		}
	}
}

// chunkReader delivers s at most n bytes per Read.
type chunkReader struct {
	s string
	n int
}

func (r *chunkReader) Read(b []byte) (int, error) {
	if r.s == "" {
		return 0, io.EOF
	}
	k := copy(b[:min(len(b), r.n)], r.s)
	r.s = r.s[k:]
	return k, nil
}
