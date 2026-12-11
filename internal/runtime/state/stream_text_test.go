package state_test

import (
	"bufio"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/statetest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// streamCharBounds returns the byte offsets of the characters of text in CodePoints (an invalid byte is
// a character of its own), and the end of text: the offset of character i is bounds[i]. In Bytes it is
// the identity.
func streamCharBounds(text string, unit input.PositionUnit) []int {
	bounds := make([]int, 0, len(text)+1)
	for off := 0; off < len(text); {
		bounds = append(bounds, off)
		if unit == input.Bytes {
			off++
			continue
		}
		_, size := utf8.DecodeRuneInString(text[off:])
		off += size
	}
	return append(bounds, len(text))
}

func TestStreamTextSnapshots(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("aé😀\xff\xc0z\n", 700)
	for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
		t.Run(unit.String(), func(t *testing.T) {
			in := state.Input{Unit: unit, Reader: bufio.NewReader(strings.NewReader(text)), BaseLine: 1, BaseCol: 1}
			in.Fill(1 << 20)
			// The ranges are in units of the parse: characters in CodePoints, which Text takes as
			// the byte offsets of their boundaries.
			bounds := streamCharBounds(text, unit)
			n := in.Count()
			if n != len(bounds)-1 {
				t.Fatalf("count %d, want %d characters", n, len(bounds)-1)
			}
			want := func(start, end int) string {
				if unit == input.Bytes {
					return text[start:end]
				}
				return string([]rune(text)[start:end])
			}
			var retained []string
			var expected []string
			rng := rand.New(rand.NewPCG(20261011, 16))
			for range 500 {
				start := rng.IntN(n + 1)
				end := start + rng.IntN(n-start+1)
				got := in.Text(bounds[start], bounds[end])
				if got != want(start, end) {
					t.Fatalf("[%d:%d]: %q", start, end, got)
				}
				retained = append(retained, got)
				expected = append(expected, want(start, end))
				if in.StreamText.End-in.StreamText.Base > state.StreamTextChunk || len(in.StreamText.Source) > 4*state.StreamTextChunk {
					t.Fatal("snapshot exceeded its retention bound")
				}
			}
			in.Discard(bounds[n])
			if in.StreamText.Source != "" {
				t.Fatal("discard retained snapshot source")
			}
			in.Reader = bufio.NewReader(strings.NewReader(strings.Repeat("y", len(text))))
			in.Eof = false
			in.Fill(2 * len(text))
			for i, got := range retained {
				if got != expected[i] {
					t.Fatalf("retained text %d changed", i)
				}
			}
		})
	}
}

func TestStreamTextSnapshotNearMaximumPosition(t *testing.T) {
	t.Parallel()
	for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
		in := state.Input{Unit: unit, Base: int(^uint(0)>>1) - 128, Reader: bufio.NewReader(strings.NewReader(strings.Repeat("x", 100)))}
		in.Fill(in.Base + 100)
		if got := in.Text(in.Base, in.Base+10); got != "xxxxxxxxxx" {
			t.Fatal(got)
		}
		if state.StreamTextSnapshots && in.StreamText.End != in.Base+100 {
			t.Fatal("snapshot end overflowed")
		}
	}
}

func TestStreamTextSnapshotBoundaries(t *testing.T) {
	t.Parallel()
	for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
		for _, size := range []int{63, 64, 1024, 1025, 3000} {
			t.Run(fmt.Sprintf("%s/%d", unit, size), func(t *testing.T) {
				var data strings.Builder
				for i := range size {
					data.WriteByte(byte('a' + i%26))
				}
				text := data.String()
				in := state.Input{Unit: unit, Reader: bufio.NewReader(strings.NewReader(text)), BaseLine: 1, BaseCol: 1}
				in.Fill(size)
				for _, r := range [][2]int{{0, 0}, {0, 1}, {0, min(1024, size)}, {0, min(1025, size)}, {min(1010, size), min(1040, size)}, {0, min(32, size)}, {size - 1, size}} {
					if got := in.Text(r[0], r[1]); got != text[r[0]:r[1]] {
						t.Fatalf("range %v: %q", r, got)
					}
				}
				// A commit at size discards the input before size - 1 and cuts text at size: the unit
				// the discard keeps for line starts is not part of any text.
				in.Discard(size - 1)
				in.TextFloor = size
				if got := in.Text(0, size); got != "" {
					t.Fatalf("text before the commit point: %q", got)
				}
				in.TextFloor = size - 1
				if got := in.Text(0, size); got != text[size-1:] {
					t.Fatalf("clipped text: %q", got)
				}
			})
		}
	}
}

// Text extraction must never trigger a reader call just to fill a snapshot.
func TestStreamTextSnapshotDoesNotReadAhead(t *testing.T) {
	t.Parallel()
	for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
		reader := &statetest.OneByteReader{Source: strings.Repeat("x", 200)}
		in := state.Input{Unit: unit, Reader: bufio.NewReader(reader)}
		in.Fill(1)
		calls := reader.Calls
		if got := in.Text(0, 1); got != "x" || reader.Calls != calls {
			t.Fatal("text read ahead")
		}
		if in.StreamText.Source != "" {
			t.Fatal("tiny fragment allocated a snapshot")
		}
	}
}

func TestStreamTextSnapshotRetainedMalformedResults(t *testing.T) {
	t.Parallel()
	prog := enginetest.MustCompile(t, `rule main = rows:row* #stream $$
rule row = x:(!"\n" .)+ #atomic "\n"`)
	text := strings.Repeat("é😀a\xff\xc0z\n", 700)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			t.Run(fmt.Sprintf("%s/%s", backend, unit), func(t *testing.T) {
				opts := ParseOptions{Backend: backend, Unit: unit}
				whole, err := prog.ParseWith("main", text, opts)
				if err != nil {
					t.Fatal(err)
				}
				rows := whole.Field("rows") // its elements convert positions with the whole parse's converter
				var got []value.Node
				err = prog.ParseStreamWith("main", strings.NewReader(text), func(n value.Node) error { got = append(got, n); return nil }, opts)
				if err != nil || len(got) != rows.Len() {
					t.Fatalf("rows=%d, want %d: %v", len(got), rows.Len(), err)
				}
				for i, n := range got {
					a, _ := n.MarshalJSON()
					b, _ := rows.Elem(i).MarshalJSON()
					if string(a) != string(b) {
						t.Fatalf("row %d differs", i)
					}
				}
			})
		}
	}
}

func TestStreamTextSnapshotSplitUTF8(t *testing.T) {
	t.Parallel()
	prog := enginetest.MustCompile(t, `rule main = rows:row* #stream $$
rule row = x:(!"\n" .)+ #atomic "\n"`)
	text := strings.Repeat(strings.Repeat("é😀\xff\xc0a", 40)+"\n", 30)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			t.Run(fmt.Sprintf("%s/%s", backend, unit), func(t *testing.T) {
				opts := ParseOptions{Backend: backend, Unit: unit}
				whole, err := prog.ParseWith("main", text, opts)
				if err != nil {
					t.Fatal(err)
				}
				rows := whole.Field("rows") // its elements convert positions with the whole parse's converter
				var got []value.Node
				err = prog.ParseStreamWith("main", &statetest.OneByteReader{Source: text}, func(n value.Node) error { got = append(got, n); return nil }, opts)
				if err != nil || len(got) != rows.Len() {
					t.Fatalf("rows=%d, want %d: %v", len(got), rows.Len(), err)
				}
				for i, n := range got {
					a, _ := n.MarshalJSON()
					b, _ := rows.Elem(i).MarshalJSON()
					if string(a) != string(b) {
						t.Fatalf("row %d differs", i)
					}
				}
			})
		}
	}
}
