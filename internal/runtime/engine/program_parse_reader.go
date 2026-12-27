package engine

import (
	"errors"
	"fmt"
	"io"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// source is the input of a parse as its admission sees it, which decides how the parse resolves its
// default compute budget and checks its Input limit (spec/runtime/parsing.md#reader-input):
//
//   - a string, whose length is known: the default budget is that of its length in the unit, and
//     Input is checked before the parse;
//   - a source with a size (an io.ReaderAt): the same, with the length in code points counted over
//     the source when a decision needs it;
//   - a reader of chunks (an io.Reader or a stream), whose length is known only at its end: the
//     default budget is that of the furthest position the parse demands (BudgetControl.Demand),
//     and Input fails the parse when it demands a unit beyond the limit (Input.Fill).
type source struct {
	text   string
	chunks bool
	at     io.ReaderAt // a source with a size
	size   int64
}

// textSource is the source of a string parse.
func textSource(s string) source { return source{text: s} }

// chunkSource is the source of a reader of chunks.
func chunkSource() source { return source{chunks: true} }

// sizedSource is the source of the first size bytes of r.
func sizedSource(r io.ReaderAt, size int64) source { return source{at: r, size: size} }

// limits resolves the limits of a parse of src with the options o (state.ResolveLimits) and checks
// its Input limit when its length is known. adaptive reports the budget of a reader of chunks; lazy,
// when not nil, counts the code points of a source with a size whose default budget is that of a
// lower bound of them (BudgetControl.Lazy).
func (src source) limits(o ParseOptions) (lim runtime.Limits, adaptive bool, lazy func() uint64, err error) {
	switch {
	case src.chunks:
		lim, adaptive := state.ResolveLimits(o.Limits, 0, true)
		return lim, adaptive, nil, nil
	case src.at != nil:
		n, lazy, err := src.units(o)
		if err != nil {
			return runtime.Limits{}, false, nil, err
		}
		lim, adaptive := state.ResolveLimits(o.Limits, n, false)
		return lim, adaptive, lazy, state.CheckInputUnits(lim, n)
	}
	lim, adaptive = state.ResolveLimits(o.Limits, state.InputUnits(src.text, o.Unit), false)
	return lim, adaptive, nil, state.CheckInput(lim, src.text, o.Unit)
}

// units returns the length of a source with a size in the unit of the parse, as far as the limits
// of the parse need it: its size in bytes, which bounds its code points from above, unless the
// Input limit depends on the exact count, which it then counts over the source as the string parse
// counts its input (state.CheckInput). Under the default compute budget, whose size depends on the
// count, it returns a lower bound of the count and lazy, which counts the code points once the units
// of the parse pass the budget of the bound (state.LazyBound), or the count itself in the reference
// build. A source in code points whose UTF-8 is longer than the longest input of any parse fails
// before it is counted.
func (src source) units(o ParseOptions) (n uint64, lazy func() uint64, err error) {
	if src.size < 0 {
		return 0, nil, fmt.Errorf("negative input size %d", src.size)
	}
	n = uint64(src.size)
	if o.Unit == input.Bytes {
		return n, nil, nil
	}
	if n > limits.MaxInput {
		return 0, nil, &runtime.LimitError{Kind: runtime.LimitInput, Limit: limits.MaxInput, Requested: n, Encoding: "UTF-8"}
	}
	if n > state.ResolveInput(o.Limits.Input) {
		n, err = countCodePoints(o, src.at, src.size)
		return n, nil, err
	}
	if o.Limits.Compute != 0 || !state.BudgetControlsEnabled {
		return n, nil, nil
	}
	lower, pending := state.LazyBound(n)
	if !pending {
		return lower, nil, nil
	}
	if !state.LazyInputCount {
		n, err = countCodePoints(o, src.at, src.size)
		return n, nil, err
	}
	return lower, func() uint64 {
		n, err := countCodePoints(o, src.at, src.size)
		if err != nil {
			panic(state.Fatal{Err: err})
		}
		return n
	}, nil
}

// countBlock is the size of the blocks in which countCodePoints reads a source.
const countBlock = 64 << 10

// countCodePoints counts the code points of the first size bytes of r, each byte of invalid UTF-8
// counting as one, as utf8.RuneCount does. It checks the context of the parse between blocks. A
// source shorter than size fails with errShortSource.
func countCodePoints(o ParseOptions, r io.ReaderAt, size int64) (uint64, error) {
	buf := make([]byte, countBlock+utf8.UTFMax)
	var n uint64
	carry := 0 // bytes of an incomplete character at the end of the last block
	for off := int64(0); off < size; {
		if o.Context != nil {
			if err := o.Context.Err(); err != nil {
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
			// Keep an incomplete character at the end for the next block, which may complete it.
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

// ParseReaderWith parses the input that r yields until its end, read as the parse demands it, with
// the rule start and the options o. It returns what ParseWith returns for that input, except that
// its default compute budget and its Input limit follow the rule of a reader of chunks (source). A
// read error other than io.EOF ends the parse with that error.
func (prog *Program) ParseReaderWith(start string, r io.Reader, o ParseOptions) (value.Node, error) {
	n, err := prog.parseSource(start, chunkSource(), r, o)
	return value.NodeOf(n), err
}

// ParseReaderAtWith parses the first size bytes of r, read as the parse demands them, with the
// rule start and the options o. It returns what ParseWith returns for those bytes as a string. A
// read error ends the parse with that error, and a source shorter than size fails.
func (prog *Program) ParseReaderAtWith(start string, r io.ReaderAt, size int64, o ParseOptions) (value.Node, error) {
	n, err := prog.parseSource(start, sizedSource(r, size), &sizedReader{r: r, size: size}, o)
	return value.NodeOf(n), err
}

// parseSource parses the input of src as ParseWith parses a string: the string of a text source,
// or else the input that r yields, read as the parse demands it. A reader parse keeps the whole
// input that it reads. It runs the passes of the parse (planPasses) and returns the stored value of
// the parse.
func (prog *Program) parseSource(start string, src source, r io.Reader, o ParseOptions) (n *valueimpl.Node, err error) {
	reportCompute(o, nil)
	if err := state.ValidateStreamDiagnostics(o, false); err != nil {
		return nil, err
	}
	// Initialization can interrupt before run installs its execution recovery.
	// Preserve caller panics: run already distinguishes bytecode faults from
	// caller panics, so an outer boundary must not classify them again.
	defer func() {
		if x := recover(); x != nil {
			if f, ok := x.(state.Fatal); ok {
				n, err = nil, f.Err
			} else if cp, ok := x.(state.ContextPanic); ok {
				panic(cp.Value)
			} else {
				panic(x)
			}
		}
	}()
	start = prog.ResolveStart(start) // an empty name selects the default start rule
	if err := prog.checkMode(o, false); err != nil {
		return nil, err
	}
	if err := prog.admitPasses(start, o); err != nil {
		return nil, err
	}
	ps := prog.planPasses(start, o)
	active, _, control, err := prog.admitFirst(start, o, ps, optionsFamily(o), false, src)
	if err != nil {
		return nil, err
	}
	defer reportCompute(o, control)
	control.Check()
	p := state.AcquirePooledParser(&active.sharedProgram)
	defer func() { p.ReleaseBatchScratch() }() // the parser of the last pass
	switch {
	case r == nil:
		p.Input = state.NewControlledTextInput(src.text, o.Unit, !o.Recognize, p.Scratch, control)
	case src.chunks:
		p.SetReaderInput(r, o.Unit, control, int(state.ResolveInput(o.Limits.Input)))
	default:
		p.SetReaderInput(r, o.Unit, control, 0) // admitParse checked Input
	}
	commits := p.ReaderCommits
	// The recovery pass reads the input from its start. A source with a size is read again from
	// there, so the strict pass keeps none of the input for it; a reader of chunks cannot be, so the
	// strict pass keeps what it drops, outside its window and within the memory count. Either way it
	// keeps the entries of the adoptable rules that its commits would drop, which the
	// recovery pass reads as a parse of a string does.
	rereads := src.at != nil && ps.mut != state.PassReaderAtKept
	switch {
	case !ps.recovers || !commits:
	case rereads || ps.mut != state.PassRereadCounted:
		rules, err := active.ruleSet(active.backend(o.Backend), optionsFamily(o), control)
		if err != nil {
			return nil, err
		}
		p.KeepForReread(!rereads, rules, prog.keptRules(o))
	default:
		p.ReaderCommits = false // the mutant: the strict pass holds the whole input in its window
	}
	ps.keepCheckpoints(p)
	n, err = active.runBatchPass(p, o, start, control, ps.first())
	strictErr := ps.fallsBack(p, err)
	if strictErr == nil {
		return n, err
	}
	if stop := p.RereadStop(); stop != nil {
		// The memory limit left no room for the input that the recovery pass would read again,
		// with no strict entry kept, so that pass stops for memory before it starts.
		return nil, stop
	}
	strict := active
	if active, err = prog.recoveryProgram(start, o, optionsFamily(o), control); err != nil {
		return nil, err
	}
	var reread io.Reader
	if rereads {
		reread = &sizedReader{r: src.at, size: src.size}
	}
	q, err := ps.startRecoveryPass(p, strictErr, strict, active, o.Backend, optionsFamily(o), control, commits, reread)
	if err != nil {
		return nil, err
	}
	p = q
	n, err = active.runBatchPass(p, o, start, control, recoveryPass)
	err, ok := ps.outcome(p, strictErr, err)
	if !ok {
		n = nil
	}
	return n, err
}

// runBatchPass runs the pass run of a whole-input parse with the options o on p, whose input is
// set: a strict pass inserts nothing, and any other pass inserts under the whole missing-token
// limit when the program of active inserts.
func (active *Program) runBatchPass(p *state.Parser, o ParseOptions, start string, control *state.BudgetControl, run passRun) (n *valueimpl.Node, err error) {
	control.AttachMemory(p)
	p.MaxDepth, _ = state.DepthLimit(o, o.Backend) // admitParse rejected an invalid limit
	p.Expectations = o.Expectations
	p.DeferMemo = true
	p.ContextMemoOff = o.ContextMemoOff
	p.SetTuning(o.Tune)
	p.ContextMemoExamined = o.ContextMemoExamined
	run.set(p)
	if !run.strict && o.MissingTokens > 0 && active.HasMissing {
		p.StartMissing(o.MissingTokens)
	}
	if o.Traced() {
		p.SetTrace(o.Trace, o.Profiles)
		p.SelectTrace(o.TraceSelection)
		defer p.CloseTrace()
	}
	n, err = active.Run(p, o.Backend, start)
	if !p.Aborted {
		control.Check()
	}
	if f := o.Tune.PassEnd; f != nil {
		f(p, err)
	}
	if o.Recognize {
		n = nil
	}
	return n, err
}
