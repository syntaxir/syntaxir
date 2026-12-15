package state

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// streamWithInput returns a parser of a stream in unit whose buffer holds text, all of the stream so
// far, and which demanded the input up to just before demanded.
func streamWithInput(text string, unit input.PositionUnit, demanded int) *Parser {
	p := &Parser{}
	p.Stream, p.Unit, p.Farthest = true, unit, -1
	p.BaseLine, p.BaseCol = 1, 1
	p.Control = &BudgetControl{Demanded: demanded}
	if unit == input.Bytes {
		p.Bs = []byte(text)
	} else {
		p.In = []rune(text)
	}
	return p
}

// TestStreamKeepLowIgnoresTheSplit checks that the first commit of a stream keeps the line starts
// below the furthest position demanded, in Bytes past the rest of a character decoded there, and not
// those of the input loaded, so that how the reader split the input changes none of them.
func TestStreamKeepLowIgnoresTheSplit(t *testing.T) {
	if !BudgetControlsEnabled {
		t.Skip("the reference build tracks no demanded position")
	}
	t.Parallel()
	const text = "a\nb\né\nc"
	lead := strings.Index(text, "é")
	cases := []struct {
		name     string
		unit     input.PositionUnit
		demanded int
		loaded   []int
		keepTo   int
	}{
		{"before é in bytes", input.Bytes, lead, []int{lead + 1, lead + 2, len(text)}, lead},
		{"é decoded in bytes", input.Bytes, lead + 1, []int{lead + 2, len(text)}, lead + 2},
		{"é in code points", input.CodePoints, 5, []int{5, 6, 7}, 5},
	}
	for _, c := range cases {
		for _, loaded := range c.loaded {
			t.Run(fmt.Sprintf("%s/%d", c.name, loaded), func(t *testing.T) {
				src := text
				if c.unit == input.Bytes {
					src = text[:loaded]
				} else {
					src = string([]rune(text)[:loaded])
				}
				p := streamWithInput(src, c.unit, c.demanded)
				p.streamDiscard(1)
				sl := p.streamLines
				if !sl.lowSet || sl.keepTo != c.keepTo {
					t.Fatalf("keepTo = %d (set %v), want %d", sl.keepTo, sl.lowSet, c.keepTo)
				}
				if want := []int{2, 4}; !slices.Equal(sl.low, want) {
					t.Errorf("low = %v, want %v", sl.low, want)
				}
				if _, kept, bytes := p.StreamLineStarts(); kept != 2 || bytes != uint64(len(sl.starts)+2)*lineStartBytes {
					t.Errorf("%d line starts kept counted as %d bytes", kept, bytes)
				}
				// The memory count holds lineStartBytes for each line start, by number and not by capacity.
				held := p.heldBytes()
				sl.low = append(slices.Clip(sl.low), 6)
				sl.starts = append(slices.Clip(sl.starts), 6)
				if d := p.heldBytes() - held; d != 2*lineStartBytes {
					t.Errorf("two more line starts add %d bytes to the memory count, want %d", d, 2*lineStartBytes)
				}
			})
		}
	}
}

// TestStreamLineColBelowUnkept checks that the line of a position below the base of a stream that
// the stream did not keep is an internal error, before the first commit and past keepTo, and that the
// positions it kept have the line and column of a scan from the start.
func TestStreamLineColBelowUnkept(t *testing.T) {
	if !BudgetControlsEnabled {
		t.Skip("the reference build tracks no demanded position")
	}
	t.Parallel()
	const text = "ab\ncd\nef\ngh\nij\nkl\n"
	p := streamWithInput(text, input.Bytes, 7)
	p.Base = 5 // as if a commit discarded the input before it without a first commit
	p.Bs = p.Bs[5:]
	if msg := lineColPanic(p, 1); !strings.Contains(msg, "internal error: the line of position 1 below the stream's base 5") {
		t.Errorf("before the first commit: %q", msg)
	}
	p = streamWithInput(text, input.Bytes, 7)
	p.streamDiscard(len(text) - 4)
	if p.Base != len(text)-4 || p.streamLines.keepTo != 7 {
		t.Fatalf("base %d, keepTo %d", p.Base, p.streamLines.keepTo)
	}
	for _, c := range []struct{ pos, line, col int }{{0, 1, 1}, {2, 1, 3}, {3, 2, 1}, {6, 3, 1}, {7, 3, 2}} {
		if line, col := p.lineCol(c.pos); line != c.line || col != c.col {
			t.Errorf("position %d: %d:%d, want %d:%d", c.pos, line, col, c.line, c.col)
		}
	}
	if msg := lineColPanic(p, 8); !strings.Contains(msg, fmt.Sprintf("internal error: the line of position 8 below the stream's base %d", p.Base)) {
		t.Errorf("past keepTo: %q", msg)
	}
}

// lineColPanic returns the message of the internal error that lineCol(pos) panics with, or "".
func lineColPanic(p *Parser, pos int) (msg string) {
	defer func() {
		if f, ok := recover().(Fatal); ok && f.Err != nil {
			msg = f.Err.Error()
		}
	}()
	p.lineCol(pos)
	return ""
}
