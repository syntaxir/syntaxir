package libgo

import (
	"bufio"
	"fmt"
	"slices"
	"strings"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestStreamKeepLowIgnoresTheSplit checks what the first commit of a stream keeps below its base when
// the input loaded then ends inside a character: the reader delivered "a\nb\n" and the first bytes
// of "é", one byte at a time or three. The line starts kept and, in code points, the copy that
// converts offsets end at the furthest offset demanded, past the rest of a character decoded there,
// and not at the input loaded, so the split changes none of them.
func TestStreamKeepLowIgnoresTheSplit(t *testing.T) {
	t.Parallel()
	const text = "a\nb\né\nc"
	lead := strings.Index(text, "é")
	cases := []struct {
		name     string
		unit     sxirinput.PositionUnit
		demanded int
		// loaded are the inputs loaded at the first commit, which split "é" or not.
		loaded []int
		lowTo  int
	}{
		// The parse demanded up to "é": an incomplete "é" after it is not kept.
		{"before é in code points", sxirinput.CodePoints, lead, []int{lead + 1, lead + 2, len(text)}, lead},
		{"before é in bytes", sxirinput.Bytes, lead, []int{lead + 1, lead + 2, len(text)}, lead},
		// The parse decoded "é", which demands its first byte and loads the rest.
		{"é decoded in code points", sxirinput.CodePoints, lead + 1, []int{lead + 2, len(text)}, lead + 2},
		{"é decoded in bytes", sxirinput.Bytes, lead + 1, []int{lead + 2, len(text)}, lead + 2},
	}
	for _, c := range cases {
		for _, loaded := range c.loaded {
			t.Run(fmt.Sprintf("%s/%d", c.name, loaded), func(t *testing.T) {
				p := streamWindow(text[:loaded], c.unit, false)
				s := p.Stream
				s.demanded = c.demanded
				p.streamDiscard(1)
				if !s.lowSet || s.lowTo != c.lowTo {
					t.Fatalf("lowTo = %d (set %v), want %d", s.lowTo, s.lowSet, c.lowTo)
				}
				if want := []int{2, 4}; !slices.Equal(s.lowStarts, want) {
					t.Errorf("lowStarts = %v, want %v", s.lowStarts, want)
				}
				copied := 0
				if c.unit == sxirinput.CodePoints && c.lowTo > lead {
					copied = c.lowTo
				}
				if len(s.prefix.src) != copied || s.prefix.src != text[:copied] {
					t.Errorf("the copy is %q, want %q", s.prefix.src, text[:copied])
				}
				// The memory count holds lineStartBytes for each line start, by number and not by
				// capacity, and the copy with its index.
				s.reader = bufio.NewReader(strings.NewReader(""))
				held := p.heldBytes()
				s.lowStarts = append(slices.Clip(s.lowStarts), 6)
				s.nlStarts = append(slices.Clip(s.nlStarts), 6)
				if d := p.heldBytes() - held; d != 2*lineStartBytes {
					t.Errorf("two more line starts add %d bytes to the memory count, want %d", d, 2*lineStartBytes)
				}
				held, index := p.heldBytes(), s.prefix.bytes()
				s.prefix.reset(text)
				if d, want := p.heldBytes()-held, uint64(len(text)-copied)+s.prefix.bytes()-index; d != want {
					t.Errorf("a copy of %d more bytes adds %d bytes to the memory count, want %d", len(text)-copied, d, want)
				}
			})
		}
	}
}

// TestStreamErrorAtUnkept checks that a syntax error at an offset below the commit point that the
// stream did not keep is an internal error, before the first commit and past lowTo, and that the
// offsets it kept have the line and column of a scan from the start.
func TestStreamErrorAtUnkept(t *testing.T) {
	t.Parallel()
	const text = "ab\ncd\néf\ngh\nij\nkl\n"
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		t.Run(unit.String(), func(t *testing.T) {
			p := streamWindow(text, unit, false)
			s := p.Stream
			s.lineRef = 5 // as if a commit discarded the input before it without a first commit
			if msg := streamErrorPanic(p, 1); !strings.Contains(msg, "internal error: the line of offset 1 below the commit point 5") {
				t.Errorf("before the first commit: %q", msg)
			}
			p = streamWindow(text, unit, false)
			s = p.Stream
			s.demanded = 8 // through "é"
			p.streamDiscard(len(text) - 4)
			if s.lineRef != len(text)-3 || s.lowTo != 8 {
				t.Fatalf("lineRef %d, lowTo %d", s.lineRef, s.lowTo)
			}
			for _, off := range []int{0, 2, 3, 6, 8} {
				pos, line, col := p.streamErrorAt(off)
				wantLine, wantCol := naiveLineCol(text, off, unit)
				if want := p.position(off); pos != want || line != wantLine || col != wantCol {
					t.Errorf("offset %d: %d:%d:%d, want %d:%d:%d", off, pos, line, col, want, wantLine, wantCol)
				}
			}
			if msg := streamErrorPanic(p, 9); !strings.Contains(msg, fmt.Sprintf("internal error: the line of offset 9 below the commit point %d", s.lineRef)) {
				t.Errorf("past lowTo: %q", msg)
			}
		})
	}
}

// streamErrorPanic returns the message of the internal error that streamErrorAt(off) panics with, or "".
func streamErrorPanic(p *Parser, off int) (msg string) {
	defer func() {
		if f, ok := recover().(fatal); ok {
			msg = f.err.Error()
		}
	}()
	p.streamErrorAt(off)
	return ""
}
