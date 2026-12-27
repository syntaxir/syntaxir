package libgo

import (
	"bufio"
	"io"
	"math/rand/v2"
	"strings"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// pieceReader yields its text in reads of the given sizes, the last one repeated.
type pieceReader struct {
	text  string
	sizes func() int
}

func (r *pieceReader) Read(b []byte) (int, error) {
	if r.text == "" {
		return 0, io.EOF
	}
	n := copy(b, r.text[:min(len(r.text), max(1, r.sizes()))])
	r.text = r.text[n:]
	return n, nil
}

// TestStreamIndex checks the conversions of a stream in code points that reads its input as a parse
// does, one character after another, against decoding from the start. The input arrives in reads of
// one byte, in random reads and whole. The index holds the decided blocks of the window only, each
// as an index of the whole input holds it, and its memory count does not depend on the reads.
func TestStreamIndex(t *testing.T) {
	t.Parallel()
	for round := range uint64(120) {
		text := strings.Repeat("a", int(round%5)*50) + positionText(rand.New(rand.NewPCG(round, 1)), 400)
		offs := boundaries(text)
		counts, starts := decodedBlocks(text)
		var want []uint64
		for mode, name := range []string{"bytes", "random reads", "whole"} {
			sizes := rand.New(rand.NewPCG(round, 2))
			reader := &pieceReader{text: text, sizes: func() int { return []int{1, sizes.IntN(100), len(text)}[mode] }}
			p := &Parser{Stream: &streamInput{reader: bufio.NewReader(reader), baseLine: 1, baseCol: 1}}
			s := p.Stream
			rng := rand.New(rand.NewPCG(round, 3))
			var memory []uint64
			floor := 0
			for k := 0; k < len(offs); k++ {
				p.Pos = offs[k]
				// The parse reads the character at its position whole before it goes on.
				_, _, _ = p.streamPeek()
				if rng.IntN(3) == 0 {
					j := floor + rng.IntN(k-floor+1)
					switch rng.IntN(4) {
					case 0:
						needed := s.index.needed
						if got := p.observedPosition(offs[j]); got != j || s.index.needed != needed {
							t.Fatalf("round %d, %s: observedPosition(%d) = %d with %d blocks needed, want %d with %d", round, name, offs[j], got, s.index.needed, j, needed)
						}
					case 1:
						if got := p.offsetOf(j); got != offs[j] {
							t.Fatalf("round %d, %s: offsetOf(%d) = %d, want %d", round, name, j, got, offs[j])
						}
					case 2:
						j = k
						fallthrough
					default:
						if got := int(p.At(offs[j])); got != j {
							t.Fatalf("round %d, %s: At(%d) = %d, want %d", round, name, offs[j], got, j)
						}
					}
				}
				if k > floor && rng.IntN(20) == 0 {
					floor = k
					p.streamDiscard(offs[k] - 1)
					s.textFloor = offs[k]
				}
				memory = append(memory, s.indexBytes())
				x := &s.index
				if !x.started {
					continue
				}
				if x.from < s.base || x.from%posBlock != 0 {
					t.Fatalf("round %d, %s: the index starts at %d, the window at %d", round, name, x.from, s.base)
				}
				for b := range x.counts {
					at := x.from>>posBlockBits + b
					if x.counts[b] != counts[at] || x.starts[b] != starts[at] {
						t.Fatalf("round %d, %s: block %d of the window is %#x %#x, want %#x %#x", round, name, at, x.counts[b], x.starts[b], counts[at], starts[at])
					}
				}
			}
			if mode == 0 {
				want = memory
				continue
			}
			for k := range want {
				if memory[k] != want[k] {
					t.Fatalf("round %d: the index counts %d bytes at %d with %s, and %d with reads of one byte", round, memory[k], offs[k], name, want[k])
				}
			}
		}
	}
}

// TestStreamIndexMemory checks that the index of a stream many windows long stays within its window:
// the blocks held and the blocks counted.
func TestStreamIndexMemory(t *testing.T) {
	t.Parallel()
	const elements = 20000
	element := "日本語 é abc\n"
	p := &Parser{Stream: &streamInput{reader: bufio.NewReader(strings.NewReader(strings.Repeat(element, elements))), baseLine: 1, baseCol: 1}}
	s := p.Stream
	chars := len([]rune(element))
	for i := range elements {
		for end := (i + 1) * len(element); p.Pos < end; {
			_, size, _ := p.streamPeek()
			p.Pos += size
		}
		if got := p.position(p.Pos); got != (i+1)*chars {
			t.Fatalf("position(%d) = %d, want %d", p.Pos, got, (i+1)*chars)
		}
		p.streamDiscard(p.Pos - 1)
		s.textFloor = p.Pos
		if n := s.indexBytes(); n == 0 || n > 2*posBlockBytes {
			t.Fatalf("the index counts %d bytes after the commit at %d", n, p.Pos)
		}
		if held := len(s.index.counts) * posBlock; len(s.bs) > 4*4096 || held > len(s.bs)+posBlock {
			t.Fatalf("the index holds blocks of %d bytes for a window of %d", held, len(s.bs))
		}
	}
}

// TestStreamIndexPrefix checks the conversions of a stream before its repetition once commits have
// discarded that input: they go through the index of the copy, which counts with the copy for the
// whole stream.
func TestStreamIndexPrefix(t *testing.T) {
	t.Parallel()
	head := strings.Repeat("é日", 40)
	text := head + strings.Repeat("x日", 4000)
	p := &Parser{Stream: &streamInput{reader: bufio.NewReader(strings.NewReader(text)), baseLine: 1, baseCol: 1}}
	s := p.Stream
	offs := boundaries(text)
	for k, off := range offs {
		p.Pos = off
		_, _, _ = p.streamPeek()
		if off == len(head) {
			p.StreamStart()
		}
		if off > len(head) && k%100 == 0 {
			p.streamDiscard(off - 1)
			s.textFloor = off
		}
	}
	if s.base <= len(head) {
		t.Fatal("no commit discarded the input before the repetition")
	}
	for k, off := range offs {
		if off > len(head) {
			break
		}
		if got := p.position(off); got != k {
			t.Fatalf("position(%d) = %d, want %d", off, got, k)
		}
		if got := p.observedPosition(off); got != k {
			t.Fatalf("observedPosition(%d) = %d, want %d", off, got, k)
		}
	}
	if got, want := s.indexBytes(), uint64(len(head)+(len(head)>>posBlockBits+1)*posBlockBytes); got < want || got > want+3*posBlockBytes {
		t.Fatalf("the index counts %d bytes, want the %d of the copy and the blocks of the window", got, want)
	}
}

// TestStreamPositionBelowCommitFails checks that a conversion below the last commit point that
// discarded input ends the parse with an internal error, although the window still holds the block.
func TestStreamPositionBelowCommitFails(t *testing.T) {
	t.Parallel()
	p := streamWindow("é"+strings.Repeat("a", 600), sxirinput.CodePoints, true)
	for off := 2; off <= 600; off++ {
		p.position(off)
	}
	p.streamDiscard(500 - 1)
	if got := p.position(500); got != 499 {
		t.Fatalf("position(500) = %d, want 499", got)
	}
	defer func() {
		if f, ok := recover().(fatal); !ok || !strings.Contains(f.err.Error(), "before the commit point 500") {
			t.Fatalf("the position of an offset below the commit point ends with %v", f.err)
		}
	}()
	t.Fatalf("the position of an offset below the commit point is %d", p.position(498))
}

// TestStreamCommitAtRepetition checks a commit at the start of the streaming repetition, that of an
// empty first element: the index of the copy of the input before it answers the conversion of the
// commit point, and the index of the window converts what follows, whether or not a conversion had
// started it.
func TestStreamCommitAtRepetition(t *testing.T) {
	t.Parallel()
	head := "é" + strings.Repeat("a", 200) + ">"
	text := head + strings.Repeat("b日", 45)
	offs := boundaries(text)
	for _, r := range streamReads {
		for _, started := range []bool{false, true} {
			p := readStream(text, r.size)
			if started {
				// The index starts, and in one read it holds the first block only.
				p.readTo(2)
				if got := p.position(2); got != 1 {
					t.Fatalf("%s: position(2) = %d, want 1", r.name, got)
				}
			}
			p.readTo(len(head))
			p.StreamStart()
			p.commitAt()
			if s := p.Stream; s.base == 0 || s.lineRef != len(head) {
				t.Fatalf("%s: the commit at %d leaves the window at %d with the commit point %d", r.name, len(head), s.base, s.lineRef)
			}
			for k, off := range offs {
				if off < len(head) {
					continue
				}
				p.readTo(off)
				_, _, _ = p.streamPeek()
				if got := p.position(off); got != k {
					t.Fatalf("%s, index started %v: position(%d) = %d, want %d", r.name, started, off, got, k)
				}
			}
		}
	}
}

// TestStreamIndexObserved checks that the conversions of an observer do not change the memory count
// of a stream's index, where its input before the repetition is not all ASCII: an observer builds
// blocks that the parse has not needed, and the parse then converts offsets of the copy of that
// input, which need none.
func TestStreamIndexObserved(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"é" + strings.Repeat("a", 62), "é" + strings.Repeat("ab日", 100)} {
		offs := boundaries(text)
		for _, r := range streamReads {
			plain, observed := readStream(text, r.size), readStream(text, r.size)
			for k, off := range offs {
				for _, p := range []*Parser{plain, observed} {
					p.readTo(off)
					_, _, _ = p.streamPeek()
					if off == len("é") {
						p.StreamStart()
					}
				}
				if off < len("é") {
					continue
				}
				if k%3 == 2 {
					// The observer sees the end of a rule before the parse converts its range.
					if got := observed.observedPosition(off); got != k {
						t.Fatalf("%q, %s: observedPosition(%d) = %d, want %d", text, r.name, off, got, k)
					}
				}
				back := max(1, k-2)
				for _, p := range []*Parser{plain, observed} {
					if got := p.position(offs[back]); got != back {
						t.Fatalf("%q, %s: position(%d) = %d, want %d", text, r.name, offs[back], got, back)
					}
				}
				if got, want := observed.Stream.indexBytes(), plain.Stream.indexBytes(); got != want {
					t.Fatalf("%q, %s: the index counts %d bytes at %d with an observer, and %d without", text, r.name, got, off, want)
				}
			}
		}
	}
}
