package libgo

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"unicode/utf8"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// ReaderSource is the input of a reader parse (spec/runtime/parsing.md#reader-input): a reader of
// chunks, whose length the parse knows only at its end, or the first size bytes of a source with
// a size. The parse reads it into the window of a stream (streamInput), as its evaluation demands
// it, and keeps all it reads.
//
// ReaderSource is for generated parsers; not a stable API.
type ReaderSource struct {
	reader io.Reader
	at     io.ReaderAt
	size   int64
}

// ReaderInput returns the source of the reader of chunks r.
//
// ReaderInput is for generated parsers; not a stable API.
func ReaderInput(r io.Reader) ReaderSource { return ReaderSource{reader: r} }

// ReaderAtInput returns the source of the first size bytes of r.
//
// ReaderAtInput is for generated parsers; not a stable API.
func ReaderAtInput(r io.ReaderAt, size int64) ReaderSource { return ReaderSource{at: r, size: size} }

// sized reports whether the source has a size.
func (src *ReaderSource) sized() bool { return src.at != nil }

// read returns the reader of the bytes of the source.
func (src *ReaderSource) read() io.Reader {
	if src.sized() {
		return &sizedReader{r: src.at, size: src.size}
	}
	return src.reader
}

// errShortSource is the error of a source with a size that ends before its size.
var errShortSource = errors.New("the input ends before its size")

// shortSource returns the error of a source with a size that ends at byte at.
func shortSource(at, size int64) error {
	return fmt.Errorf("%w: it ends at byte %d of %d: %w", errShortSource, at, size, io.ErrUnexpectedEOF)
}

// sizedReader reads the first size bytes of r in order. A source that ends before them fails with
// errShortSource.
type sizedReader struct {
	r         io.ReaderAt
	off, size int64
}

func (s *sizedReader) Read(b []byte) (int, error) {
	if s.off >= s.size {
		return 0, io.EOF
	}
	if rest := s.size - s.off; int64(len(b)) > rest {
		b = b[:rest]
	}
	n, err := s.r.ReadAt(b, s.off)
	s.off += int64(n)
	if n == len(b) {
		return n, nil // io.ReaderAt may report io.EOF with the last bytes
	}
	if err == nil || err == io.EOF {
		if n > 0 {
			return n, nil // the next read reports the end
		}
		err = shortSource(s.off, s.size)
	}
	return n, err
}

// countBlock is the size of the blocks in which countCodePoints reads a source.
const countBlock = 64 << 10

// countCodePoints counts the code points of the first size bytes of r, each byte of invalid UTF-8
// counting as one, as utf8.RuneCount does. It observes the context of the parse between blocks, and
// a source shorter than size fails.
func countCodePoints(ctx context.Context, r io.ReaderAt, size int64) (uint64, error) {
	buf := make([]byte, countBlock+utf8.UTFMax)
	var n uint64
	carry := 0 // the bytes of an incomplete character at the end of the last block
	for off := int64(0); off < size; {
		if ctx != nil {
			if err := contextErr(ctx); err != nil {
				return 0, err
			}
		}
		k := int(min(int64(countBlock), size-off))
		got, err := r.ReadAt(buf[carry:carry+k], off)
		if got < k {
			if err == nil || err == io.EOF {
				err = shortSource(off+int64(got), size)
			}
			return 0, err
		}
		off += int64(k)
		b := buf[:carry+k]
		end := len(b)
		if off < size {
			// An incomplete character at the end waits for the next block, which may complete it.
			for i := end - 1; i >= max(0, end-utf8.UTFMax); i-- {
				if utf8.RuneStart(b[i]) {
					if !utf8.FullRune(b[i:]) {
						end = i
					}
					break
				}
			}
		}
		n += uint64(utf8.RuneCount(b[:end]))
		carry = copy(buf, b[end:])
	}
	return n, nil
}

// lazyCount is an input whose code points a parse under a default compute or memory limit has not
// counted: the limits are those of a lower bound of them until the units or the memory count pass
// them (lazyInputUnits). It is a string, or a source with a size, which the count reads.
type lazyCount struct {
	text string
	at   io.ReaderAt
	size int64
}

// pending reports whether the count is still to be made.
func (c *lazyCount) pending() bool { return c.text != "" || c.at != nil }

// count counts the code points of the input. A source that fails ends the parse with its error.
func (c *lazyCount) count(ctx context.Context) uint64 {
	if c.at == nil {
		return uint64(utf8.RuneCountInString(c.text))
	}
	n, err := countCodePoints(ctx, c.at, c.size)
	if err != nil {
		panic(fatal{err: err})
	}
	return n
}

// prepareSource is prepareText for the input of a reader parse. A reader of chunks takes the limits
// of a stream: the default compute budget of the furthest position the parse demands, and an Input
// limit that fails the parse at a demand past it (streamFill). A source with a size checks Input
// before any work on its size, and in code points on the count of its code points when the size
// passes the limit; its default compute budget is that of its length, counted lazily as a string's.
// A source in code points whose UTF-8 is longer than maxInputUnits bytes fails before it is read.
func prepareSource(o parseOptions, src *ReaderSource) parseOptions {
	if !src.sized() {
		return prepareOptions(o, 0, true)
	}
	if src.size < 0 {
		panic(fatal{err: fmt.Errorf("negative input size %d", src.size)})
	}
	max := resolveInput(o.limits.Input)
	n := uint64(src.size)
	if n > maxInputUnits && o.unit == sxirinput.CodePoints {
		panic(fatal{err: &sxirruntime.LimitError{Kind: sxirruntime.LimitInput, Limit: maxInputUnits, Requested: n, Encoding: "UTF-8"}})
	}
	count := func() uint64 {
		c, err := countCodePoints(o.context, src.at, src.size)
		if err != nil {
			panic(fatal{err: err})
		}
		return c
	}
	counted := false
	if n > max && o.unit == sxirinput.CodePoints {
		n, counted = count(), true
	}
	if n > max {
		panic(fatal{err: &sxirruntime.LimitError{Kind: sxirruntime.LimitInput, Limit: max, Requested: n}})
	}
	if o.unit == sxirinput.Bytes || counted || o.limits.Compute != 0 && o.limits.Memory != 0 || !o.controls {
		return prepareOptions(o, n, false)
	}
	lower, lazy := lazyBound(n)
	if lazy && o.eagerCount {
		return prepareOptions(o, count(), false)
	}
	o = prepareOptions(o, lower, false)
	if lazy {
		o.lazyCount = lazyCount{at: src.at, size: src.size}
	}
	return o
}

// setReaderSource makes the input of p the source src, read into the window of a stream in the
// unit of o, after the counter of the parse has started (startUnits): the window holds all the
// parse reads, and the parse has no streaming repetition.
func (p *Parser) setReaderSource(src *ReaderSource, o parseOptions) {
	p.unit, p.WideMask = o.unit, unitMask(o.unit)
	p.runOff, p.runEnd, p.runShift = 0, 0, 0
	p.setFast(math.MaxInt)
	if o.unit == sxirinput.CodePoints {
		// Offsets in the ASCII prefix that the window has loaded are their positions (streamRead).
		p.runEnd = 0
		p.setFast(0)
	}
	reader := src.read()
	if p.units.on && p.units.observes() {
		reader = &unitsReader{reader: reader, p: p}
	}
	p.Stream = &streamInput{reader: bufio.NewReader(reader), baseLine: 1, baseCol: 1, start: -1, whole: true}
	if !src.sized() {
		p.Stream.maxInput = o.maxInput
	}
}

// sparseInput reports whether the memo of a parse of an input of n offsets read in place, or of the
// input of src if src is not nil, keeps its entries sparse: an input longer than 1024 offsets, which
// a reader of chunks is taken to be, as its length is known only at its end.
func sparseInput(n int, src *ReaderSource) bool {
	if src == nil {
		return n > 1024
	}
	return !src.sized() || src.size > 1024
}

// RunParseSource parses the input of src with rule r, as RunParse parses a string.
//
// RunParseSource is for generated parsers; not a stable API.
func RunParseSource(r *Rule, src ReaderSource, opts []sxirruntime.ParseOption) (sxirvalue.Node, error) {
	o, err := ResolveOptions(r.g, opts)
	if err != nil {
		return sxirvalue.Node{}, err
	}
	return RunParseSourceResolved(r, src, o)
}

// RunParseSourceResolved is RunParseSource with resolved options.
//
// RunParseSourceResolved is for generated parsers; not a stable API.
func RunParseSourceResolved(r *Rule, src ReaderSource, o parseOptions) (sxirvalue.Node, error) {
	n, err := runParseSourceResolved(r, src, o)
	return sxirvalue.NodeOf(n), err
}

// runParseSourceResolved parses the input of src with rule r and returns its stored value.
func runParseSourceResolved(r *Rule, src ReaderSource, o parseOptions) (n *valueimpl.Node, err error) {
	defer recoverParse(&n, &err)
	o = prepareSource(o, &src)
	return parseSpend(r, "", &src, o)
}

// RunParseSourceConverted is RunParseConverted for the input of src.
//
// RunParseSourceConverted is for generated parsers; not a stable API.
func RunParseSourceConverted[T any](r *Rule, src ReaderSource, o parseOptions, conv func(*valueimpl.Node, *BudgetControl, error) T) (res T, err error) {
	defer recoverParse(&res, &err)
	o = prepareSource(o, &src)
	n, err := parseConversion(r, "", &src, o)
	c, done := conversionControl(o.unitsCtx, o.control)
	defer done()
	c.Check()
	res = conv(n, c, err)
	c.Check()
	return res, err
}

// TParseSource is TParse for the input of src.
//
// TParseSource is for generated parsers; not a stable API.
func TParseSource[T any](r *TRule, src ReaderSource, opts []sxirruntime.ParseOption, ext any, conv func(any) T) (res T, err error) {
	o, err := ResolveOptions(r.g, opts)
	if err != nil {
		return res, err
	}
	defer recoverParse(&res, &err)
	o = prepareSource(o, &src)
	return tparsePrepared(r, "", &src, o, ext, conv)
}
