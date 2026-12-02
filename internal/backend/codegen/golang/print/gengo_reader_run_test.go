package print_test

// This file is also the file run.go of the program of generatedReaderRuns, in its package main: it
// holds the runs of TestGeneratedReaderLimits and the readers and results that the engine and the
// generated parsers share.

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing/iotest"
)

// readerRun is a reader parse of the test of the limits and errors of reader input: its grammar, its
// input and how a reader yields it, its unit and its limits. The generated program and the engine
// build the same reader from it (readerRunSource, readerOf).
type readerRun struct {
	Grammar int
	Input   string
	Bytes   bool
	// Chunks are the reads of a reader of chunks; without them the reader returns the whole input
	// at once. OneByte and Half read the input one byte at a time or half of what is asked.
	Chunks  []string
	OneByte bool
	Half    bool
	// Fail ends the reads with the error "boom" after the chunks, with the last chunk if WithData.
	Fail     bool
	WithData bool
	// At reads the input as a source with a size, Size bytes long. FailAt, when positive, makes reads
	// at or past it fail with "boom".
	At     bool
	Size   int64
	FailAt int64
	// Stream parses with ParseStream and counts the elements it delivers; FromString parses the input as
	// a string, the parse that a reader parse must follow.
	Stream     bool
	FromString bool
	// Input_ and Compute are the limits of the run (Input is its input), and Canceled cancels its
	// context before it starts.
	Input_   uint64
	Compute  uint64
	Canceled bool
	// Ordinary runs the parser generated without limit controls: the run passes no compute limit,
	// context or compute report, and its result has no units.
	Ordinary bool
}

func (v readerRun) String() string {
	in := v.Input
	if len(in) > 40 {
		in = fmt.Sprintf("%q... (%d bytes)", in[:40], len(in))
	} else {
		in = fmt.Sprintf("%q", in)
	}
	return fmt.Sprintf("grammar %d input %s bytes %v chunks %q one-byte %v half %v fail %v with-data %v at %v size %d fail-at %d stream %v string %v Input %d Compute %d canceled %v ordinary %v",
		v.Grammar, in, v.Bytes, v.Chunks, v.OneByte, v.Half, v.Fail, v.WithData, v.At, v.Size, v.FailAt, v.Stream, v.FromString, v.Input_, v.Compute, v.Canceled, v.Ordinary)
}

var errBoom = errors.New("boom")

// runReader is the reader of chunks of a run.
type runReader struct {
	chunks   []string
	fail     bool
	withData bool
}

func (r *runReader) Read(b []byte) (int, error) {
	if len(r.chunks) == 0 {
		if r.fail {
			return 0, errBoom
		}
		return 0, io.EOF
	}
	n := copy(b, r.chunks[0])
	if n < len(r.chunks[0]) {
		r.chunks[0] = r.chunks[0][n:]
		return n, nil
	}
	r.chunks = r.chunks[1:]
	if len(r.chunks) == 0 && r.fail && r.withData {
		return n, errBoom
	}
	return n, nil
}

// runReaderAt is the source with a size of a run: reads at or past failAt, when positive, fail.
type runReaderAt struct {
	s      string
	failAt int64
}

func (r runReaderAt) ReadAt(b []byte, off int64) (int, error) {
	if r.failAt > 0 && off >= r.failAt {
		return 0, errBoom
	}
	end := int64(len(r.s))
	if r.failAt > 0 {
		end = min(end, r.failAt)
	}
	if off >= end {
		return 0, io.EOF
	}
	n := copy(b, r.s[off:end])
	if n < len(b) {
		if r.failAt > 0 {
			return n, errBoom
		}
		return n, io.EOF
	}
	return n, nil
}

// readerOf returns the reader of chunks of v.
func readerOf(v readerRun) io.Reader {
	switch {
	case v.Chunks != nil:
		return &runReader{chunks: append([]string(nil), v.Chunks...), fail: v.Fail, withData: v.WithData}
	case v.OneByte:
		return iotest.OneByteReader(strings.NewReader(v.Input))
	case v.Half:
		return iotest.HalfReader(strings.NewReader(v.Input))
	}
	return strings.NewReader(v.Input)
}

// renderRun formats the result of a run as the generated program does: the error, the units of a
// parse without one unless the run is ordinary, and the elements of a stream.
func renderRun(v readerRun, err error, units uint64, elements int) string {
	s := fmt.Sprintf("err %v", err)
	if err == nil && !v.Ordinary {
		s += fmt.Sprintf(" units %d", units)
	}
	if v.Stream {
		s += fmt.Sprintf(" elements %d", elements)
	}
	return s
}
