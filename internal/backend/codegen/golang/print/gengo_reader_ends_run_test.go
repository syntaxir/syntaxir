package print_test

// This file is also the file ends.go of the program of TestGeneratedReaderEndsAtLimit, in its package
// main: it holds the runs that the engine and the generated parsers share.

import (
	"context"
	"errors"
	"fmt"
	"io"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// endRun is a parse that its input ends: a parse of the first k bytes of an input whose reader then
// fails, or of an input longer than the Input limit k.
type endRun struct {
	in    string
	k     int
	end   string
	chunk int // the size of the reads
	bytes bool
	// compute and limit are the limits Compute and Input of the parse.
	compute, limit uint64
	// memory is the memory limit of the parse, and cancel cancels its context in the first read.
	memory uint64
	cancel bool
}

// The ends of the input of a run.
const (
	endError     = "error"
	endWithData  = "error with data"
	endPanic     = "panic"
	endLimit     = "Input"
	endAtError   = "error at an offset"
	endAtPanic   = "panic at an offset"
	endPanicText = "the reader panics"
)

var errEnd = errors.New("the reader fails")

// endReader yields the input of a run in reads of r.chunk bytes, and ends it as r.end says.
type endReader struct {
	endRun
	off int
	// ctx is the context of the parse. early says that the read that canceled it ended the input too,
	// with an error or a panic, which wins over the cancellation.
	ctx   context.Context
	stop  func()
	early bool
}

// read makes the cancellation of the run in its first read, whose outcome ended the input if ends.
func (r *endReader) read(ends bool) {
	if r.cancel && r.stop != nil {
		r.stop()
		r.stop, r.early = nil, ends
	}
}

func (r *endReader) Read(b []byte) (int, error) {
	stop := r.k
	if r.end == endLimit {
		stop = len(r.in)
	}
	n := copy(b, r.in[r.off:min(stop, r.off+r.chunk)])
	r.off += n
	r.read(r.end != endLimit && (n == 0 || r.end == endWithData && r.off == stop))
	switch {
	case r.end == endLimit && r.off == stop && n == 0:
		return 0, io.EOF
	case r.end == endWithData && r.off == stop:
		return n, errEnd
	case n > 0 || r.end == endLimit:
		return n, nil
	case r.end == endPanic:
		panic(endPanicText)
	}
	return 0, errEnd
}

// ReadAt reads the input as a source with a size whose reads at or past r.k fail.
func (r *endReader) ReadAt(b []byte, off int64) (int, error) {
	n := 0
	if off < int64(r.k) {
		n = copy(b, r.in[off:r.k])
	}
	r.read(n < len(b))
	if n == len(b) {
		return n, nil
	}
	if r.end == endAtPanic {
		panic(endPanicText)
	}
	return n, errEnd
}

// endParse is an entry point of a parser: it parses the input of r under its limits, stores the units
// counted in units, and returns the error. A sized one reads r as a source with the size of the input,
// and one of nodes takes storage that the memory limit counts.
type endParse struct {
	name         string
	sized, nodes bool
	parse        func(r *endReader, units *uint64) error
}

// readerEnds parses every prefix of the inputs with p, each ended in every way, under every compute
// limit up to one past the units that the parse counts without a limit. It returns the units of the
// parses without a limit, and the runs that break the decision of the compute limit
// (spec/runtime/parsing.md, Checks and Interruptions): a parse ends with it if and only if the units
// it counts exceed it, whatever else ends the parse at the same demand. So do the runs whose memory
// limit or canceled context the end of the input hides: the check before the demand that ends the parse
// observes both, and an error or a panic of the read that cancels wins.
func readerEnds(p endParse, inputs []string) (totals, broken []string) {
	ends := []string{endError, endWithData, endPanic, endLimit}
	if p.sized {
		ends = []string{endAtError, endAtPanic}
	}
	run := func(r endRun) (units uint64, early bool, err error) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		reader := &endReader{endRun: r, ctx: ctx, stop: cancel}
		defer func() {
			early = reader.early
			if x := recover(); x != nil {
				err = fmt.Errorf("panic: %v", x)
			}
		}()
		err = p.parse(reader, &units)
		return units, false, err
	}
	for _, in := range inputs {
		for k := range len(in) + 1 {
			for _, end := range ends {
				for _, chunk := range []int{1, 64} {
					for _, bytes := range []bool{false, true} {
						r := endRun{in: in, k: k, end: end, chunk: chunk, bytes: bytes, compute: sxirruntime.Unlimited}
						if end == endLimit {
							if k == 0 {
								continue // an Input of zero is the default
							}
							r.limit = uint64(k)
						}
						name := fmt.Sprintf("%s: input %q, %s at %d, reads of %d, bytes %v", p.name, in, end, k, chunk, bytes)
						total, _, free := run(r)
						totals = append(totals, fmt.Sprintf("%s: %d units, %v", name, total, free))
						for c := uint64(1); c <= total+1; c++ {
							r.compute = c
							_, _, err := run(r)
							var le *sxirruntime.LimitError
							stopped := errors.As(err, &le) && le.Kind == sxirruntime.LimitCompute
							if stopped != (total > c) || !stopped && fmt.Sprint(err) != fmt.Sprint(free) {
								broken = append(broken, fmt.Sprintf("%s, Compute %d of %d units: %v, without a limit %v", name, c, total, err, free))
							}
						}
						r.compute, r.cancel = sxirruntime.Unlimited, true
						_, early, err := run(r)
						if canceled := errors.Is(err, context.Canceled); canceled == early || early && fmt.Sprint(err) != fmt.Sprint(free) {
							broken = append(broken, fmt.Sprintf("%s, canceled in the first read: %v, without a cancellation %v", name, err, free))
						}
						if r.cancel = false; p.nodes && k == len(in)-1 {
							r.memory = 1
							var le *sxirruntime.LimitError
							if _, _, err := run(r); !errors.As(err, &le) || le.Kind != sxirruntime.LimitMemory {
								broken = append(broken, fmt.Sprintf("%s, Memory 1: %v, without a limit %v", name, err, free))
							}
						}
					}
				}
			}
		}
	}
	return totals, broken
}
