package libgo

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// streamInput is the input of a stream parse. It reads the bytes of its reader into one window in
// both position units, as a batch parse reads its string in place: the parse's offsets are absolute
// byte offsets from the start of the stream, and in code points a parse converts them to positions
// where it reports them (streamPosition). The window holds the input from base on, read from the
// reader as matching needs it. The generated input fields (Src and n) stay empty, so inlined fast
// paths fall back to the stream-aware peek and literal matching.
//
// Emit is for generated parsers; not a stable API.
type streamInput struct {
	reader *bufio.Reader
	// units is the reader of the caller's reader that observes the counter of the parse, nil for none
	// (unitsReader): the recovery pass of a reader parse makes it observe its own (moveReaderInput).
	units *unitsReader
	bs    []byte
	base  int
	// ascii is the end of the prefix of the stream that is all ASCII as far as it is loaded: in code
	// points every offset below it is its own position (Parser.posFast).
	ascii int
	// marks are character boundaries of the window in ascending order of offset, each with its
	// position in code points, about one per posBlock bytes up to the furthest conversion, from the
	// floor of the conversions on (the last commit point that discarded input); cur is the boundary
	// of the last conversion, from which the next one at or after it counts.
	marks []streamMark
	cur   streamMark
	// prefix indexes a copy of the input before the streaming repetition, where it is not all ASCII
	// (StreamStart): the ranges that enclose the repetition begin there, and their nodes are built
	// after commits have discarded that input.
	prefix posIndex
	// textFloor is the last commit point (stream.cutText): no text of a node begins before it
	// (rangeText), and text cuts every range at it, whatever input before it the buffer still holds,
	// so a text never depends on how the input arrives.
	textFloor int
	// lineRef is the offset whose line and column (1-based, in the unit) are baseLine and baseCol:
	// the start of the stream, then the commit point that last discarded input.
	lineRef, baseLine, baseCol int
	eof                        bool
	// failed is the error of the reader in code points, which the stream reports once the parse needs
	// a byte past those it holds: a complete character before the failure decodes, and an incomplete
	// one, which the failure may have cut, needs the bytes after it (streamMore).
	failed error
	// maxInput, when positive, is the longest stream the parse accepts, in units (streamFill).
	maxInput int
	// whole is set for the input of a reader parse (RunParseSource): an ordinary parse of the input
	// that the reader yields, which keeps all it reads, has no streaming repetition (start is -1)
	// and counts the texts of nodes as a parse of a string does, as no event.
	whole bool
	// start is the Id of the start rule of the stream parse, the one rule whose #stream repetition
	// streams.
	start int
	// Emit receives the committed elements of the start rule's #stream
	// repetition with the parse's budget control. Nil collects the repetition
	// as a batch parse does.
	Emit func(*valueimpl.Node, *BudgetControl) error
	// memoBase is the position of memo.slots[0], the floor of the memo: the
	// entries before it were discarded.
	memoBase int
	// scratch is the top of the capture-frame stack when the #stream
	// repetition started. Frames taken after it belong to committed elements
	// and are given back at each commit.
	scratch FrameMark
	// splitChunks is the parser's node chunk count (Parser.nodeChunks) at the last split.
	splitChunks int
	// diagnostic receives the committed recovered errors; p.diagnosed counts
	// the entries of p.Recovered already delivered to it or to tail.
	diagnostic func(*sxirvalue.SyntaxError) error
	tail       streamDiagnosticTail
	text       streamTextSnapshot
	// lines holds the line starts once the whole input is loaded and
	// nothing was discarded.
	lines []int
	// nlStarts holds the offsets after each newline in [base, nlScanned) of the window, in
	// ascending order; nlScanned is the offset up to which streamLineCol has scanned.
	nlStarts  []int
	nlScanned int
}

const streamTextChunk = 1024

// streamTextSnapshot owns a small immutable copy of already loaded input, so
// that the texts of nearby nodes share one allocation. Returned substrings
// retain at most one chunk. In code points it holds valid UTF-8 only, so that
// a text is its slice.
type streamTextSnapshot struct {
	base, end int
	source    string
}

// streamMark is a character boundary of a stream's window and its position in code points.
type streamMark struct{ off, pos int }

// unitsReader is the reader of a stream whose parse counts logical compute units and observes a
// context or a memory limit. A read of the caller's reader is no event: it counts no unit. Before the
// read it observes the context, then the memory count; after it, the context again, where an error
// other than the end of the input that the read returned with its data wins over a cancellation
// first observed then (spec/runtime/parsing.md, Checks and Interruptions).
type unitsReader struct {
	reader io.Reader
	p      *Parser
}

func (r *unitsReader) Read(dst []byte) (int, error) {
	p := r.p
	p.unitsObserve()
	n, err := r.reader.Read(dst)
	if ctx := p.units.ctx; ctx != nil {
		if cerr := contextErr(ctx); cerr != nil {
			if err != nil && err != io.EOF {
				cerr = err
			}
			panic(fatal{err: cerr})
		}
		p.units.obsAt = p.Units + budgetCheckInterval
		p.setUnitsCheck()
	}
	return n, err
}

// RunParseStream parses the input read from reader with rule r, passing each
// committed element of the rule's #stream repetition to emit.
//
// RunParseStream is for generated parsers; not a stable API.
func RunParseStream(r *Rule, reader io.Reader, emit func(sxirvalue.Node) error, opts []sxirruntime.ParseOption) error {
	if witnessFeatures {
		useFeature(r.g, featureStream)
	}
	var e func(*valueimpl.Node, *BudgetControl) error
	if emit != nil {
		e = func(n *valueimpl.Node, _ *BudgetControl) error { return emit(sxirvalue.NodeOf(n)) }
	}
	return RunParseStreamWithBudget(r, reader, e, opts)
}

// RunParseStreamWithBudget is RunParseStream with emit also given the parse's budget
// control, so that converting elements to typed values is charged to it.
//
// RunParseStreamWithBudget is for generated parsers; not a stable API.
func RunParseStreamWithBudget(r *Rule, reader io.Reader, emit func(*valueimpl.Node, *BudgetControl) error, opts []sxirruntime.ParseOption) (err error) {
	if witnessFeatures {
		useFeature(r.g, featureStream)
	}
	o, err := resolveEntryOptions(r.g, opts, true)
	if err != nil {
		return err
	}
	if emit == nil && (o.diagnostic != nil || o.diagnosticLimit > 0) {
		// A diagnostic-only stream still needs element commit boundaries.
		emit = func(*valueimpl.Node, *BudgetControl) error { return nil }
	}
	var n *valueimpl.Node
	defer recoverParse(&n, &err)
	o = prepareOptions(o, 0, true)
	// With recovery enabled the stream runs its strict pass first, which keeps the checkpoint of each
	// commit point, and on a syntax failure the recovery pass, which resumes at the last one
	// (spec/runtime/streaming.md#recovery-in-a-stream).
	first, recovers := planPasses(r, o)
	p := &Parser{unit: o.unit, MaxDepth: o.maxDepth, WideMask: unitMask(o.unit)}
	if o.unit == sxirinput.Bytes {
		p.setFast(math.MaxInt)
	}
	// In CodePoints, offsets in the ASCII prefix that the stream has loaded are their positions
	// (streamRead).
	rule := r.forPass(o, first)
	p.setGrammar(rule.g)
	p.Expectations = o.expectations
	p.setControl(o.control)
	p.startUnits(o)
	defer func() { p.reportUnits() }() // the parser of the last pass
	var units *unitsReader
	if p.units.on && p.units.observes() {
		units = &unitsReader{reader: reader, p: p}
		reader = units
	}
	p.Observation = newObservation(&o.observe, p, nil)
	defer func() { p.endStreamObservation() }()
	p.setTracking()
	p.Stream = &streamInput{reader: bufio.NewReader(reader), units: units, baseLine: 1, baseCol: 1, Emit: emit, diagnostic: o.diagnostic, start: r.Id}
	p.Stream.tail.limit = o.diagnosticLimit
	p.Stream.maxInput = o.maxInput
	p.setDeferMemo()
	// One limit for the whole stream, whose attempts its commits keep counted; a commit drops the
	// insertions before it (commitMissing), which no backtracking reaches, so the stream inserts what
	// the batch parse does.
	p.startPass(o, first)
	p.keepCheckpoints(rule, recovers)
	o.control.attachMemory(p)
	err = p.runStreamPass(rule)
	strictErr, syntax := err.(*sxirvalue.SyntaxError)
	if !syntax || !recovers {
		return err
	}
	p.stopReleased()
	// The recovery pass runs on a parser of its own over the input that the stream holds, from the
	// last commit point that the strict pass checkpointed, or from the start of the input if no
	// element was committed. The input before the commit point is gone, and so are the memo entries
	// there; the recovery pass stores its results in a memo of its own, and reads the entries of the
	// pass-independent rules that the strict pass kept, at or after its last prune
	// (handStrictEntries).
	q := &Parser{MaxDepth: o.maxDepth, pass: sxirinstrument.PassRecovery} // a stop while it is set up is its pass's
	p.handStrictEntries(q, r.forPass(o, passRecovery), o)
	at := q.resumeAt(p)
	p.moveReaderInput(q)
	o.control.releasePass()
	prev := p.endPassUnits()
	p.endStreamObservation()
	p = q
	rule = r.forPass(o, passRecovery)
	p.setGrammar(rule.g)
	p.Expectations = o.expectations
	p.setControl(o.control)
	o.control.attachMemory(p)
	p.Observation = newObservation(&o.observe, p, nil)
	p.setTracking()
	p.setDeferMemo()
	p.continueUnits(prev)
	p.Stream.memoBase = max(at, 0)
	p.startPass(o, passRecovery)
	// The strict pass's error is the first diagnostic of the stream, delivered with the first element
	// of the recovery pass, or at its end when it delivers none; the errors that the recovery pass
	// recovers leave out the first one equal to it (StrictError).
	p.StrictError = strictErr
	p.seedRecovered(strictErr)
	err = runRecoveryPass(strictErr, func() error { return p.runStreamPass(rule) })
	if _, syntax := err.(*sxirvalue.SyntaxError); syntax {
		// A recovery pass that fails leaves the strict pass's error (passOutcome).
		return strictErr
	}
	return err
}

// endStreamObservation ends the observation of a pass of a stream parse on p, if it has one.
func (p *Parser) endStreamObservation() {
	if usedFeatures&featureObserve != 0 && p.Observation != nil {
		p.releaseObservation()
	}
}

// runStreamPass runs a pass of a stream parse from the rule r on p, which the driver set up, and
// returns its error: nil or the errors it recovered when it matches the whole input, after the
// recovered errors committed last are reported, and its syntax error otherwise.
func (p *Parser) runStreamPass(r *Rule) error {
	p.Control.Check()
	_, ok := p.callTop(r)
	p.Control.Check()
	atEnd := ok && p.streamAtEnd()
	p.endUnits(!atEnd)
	if atEnd {
		// Recoveries in the successful suffix are reported before the result.
		if err := p.reportRecovered(); err != nil {
			return err
		}
		if p.Stream.tail.limit > 0 {
			return p.Stream.tail.result(p)
		}
		if len(p.Recovered) > 0 {
			return sxirvalue.SyntaxErrors(p.recoveredErrors())
		}
		return nil
	}
	return p.passError(ok)
}

// StreamStart is called when the start rule's #stream repetition starts.
// The capture frames allocated so far, including the start rule's, stay in
// use; elements allocate their nodes from chunks of their own.
func (p *Parser) StreamStart() {
	// A recovery pass that resumes enters the repetition where the strict pass did, whose prefix
	// the stream has indexed.
	if s := p.Stream; p.unit == sxirinput.CodePoints && p.Pos > s.ascii && p.ckpt.mode != checkpointResume {
		if s.base != 0 {
			panic(fatal{fmt.Errorf("internal error: the stream discarded input at %d before its repetition", s.base)})
		}
		s.prefix.reset(string(s.bs[:p.Pos]))
	}
	if nodeFrameScratch {
		p.Stream.scratch = p.FrameTop()
	} else {
		p.frameSlab = nil
	}
	p.nodeSlab, p.ptrSlab, p.fieldSlab, p.valueSlab, p.sideSlab = nil, nil, nil, nil, nil
	p.Stream.splitChunks = p.nodeChunks
	// The chunks of the prefix stay in use for the whole stream; commits return only those taken
	// since.
	p.memKept += p.memUsed
	p.memUsed = 0
	if c := p.Control; c != nil && c.values != 0 {
		// So do the texts, strings and environments counted apart from the chunks, which the first
		// commit would return as values of the elements (streamRelease). The text snapshot in use is
		// among them: the elements take one of their own, so that none is counted twice.
		p.memKept += c.values
		c.values = 0
		p.Stream.text = streamTextSnapshot{}
	}
}

// streamReport delivers the recovered errors committed since the last report; an error of the
// diagnostic callback ends the parse with it, before the element is delivered.
func (p *Parser) streamReport() {
	if err := p.reportRecovered(); err != nil {
		panic(fatal{err})
	}
}

// streamCheck observes the context, then the memory count, around the delivery of an element: before
// the report and the delivery, and after the callback returns (spec/runtime/parsing.md, Checks and
// Interruptions, Streams).
func (p *Parser) streamCheck() {
	if p.units.on {
		p.unitsObserve()
		return
	}
	p.Control.Check()
}

// streamDeliver passes the element v to the callback of the stream parse; v is final from then on,
// and a callback error ends the parse unchanged.
func (p *Parser) streamDeliver(v *valueimpl.Node) {
	if v != nil {
		D(v).SetFresh(false)
	}
	c, done := conversionControl(p.units.ctx, p.Control)
	defer done()
	p.streamFail(p.Stream.Emit(v, c))
}

// streamFail ends the parse with the error err of the stream callback, if there is one.
func (p *Parser) streamFail(err error) {
	if err != nil {
		panic(fatal{err})
	}
}

// streamRelease releases what the committed elements held, for streamCommit.
func (p *Parser) streamRelease() {
	s := p.Stream
	p.Trail = p.Trail[:0]
	// Capture frames are referenced only by active calls, and the elements'
	// calls have returned, so the frames taken since the repetition started
	// are given back.
	p.RewindFrames(s.scratch)
	// A chunk stays alive while anything in it is referenced and keeps alive
	// what its objects point to, so chunks shared by consecutive elements
	// would chain every emitted element to the parser. New chunks start once
	// the node chunk is nearly used up or more than one chunk was started.
	if len(p.nodeSlab) < nodeChunk/8 || p.nodeChunks-s.splitChunks >= 2 {
		letGo := p.memUsed
		p.nodeSlab, p.ptrSlab, p.fieldSlab, p.valueSlab, p.sideSlab = nil, nil, nil, nil, nil
		if !nodeFrameScratch {
			p.frameSlab = nil
		}
		s.splitChunks = p.nodeChunks
		// The chunks let go of hold the elements delivered so far, and so does the text copied
		// for them: their bytes are returned, except those of the expectation chunk in use and
		// the frame chunk kept.
		p.memUsed = uint64(cap(p.arena))*expIDBytes + uint64(cap(p.frameSlab))*frameBytes
		if p.countsMemory() {
			// The text snapshot in use stays held; the values before it were delivered.
			letGo += p.Control.values
			p.Control.values = 0
			if s.text.source != "" {
				p.Control.values = uint64(len(s.text.source))
			}
			// A memo entry or skip record keeps the nodes, text and strings of the elements it was
			// built in until it is pruned, so the bytes stay counted until then (retire).
			p.Control.retire(letGo - min(letGo, p.memUsed+p.Control.values))
		}
	}
}

// streamDropRecords discards what the parse keeps about the positions before pos besides the memo,
// which no later call reads, for streamCommit.
func (p *Parser) streamDropRecords(pos int) {
	// Completed calls may have shortened the trail before the commit;
	// its inactive capacity can still refer to committed elements.
	clear(p.Trail[:cap(p.Trail)])
	p.pruneSkipRecords(pos)
	p.pruneScanRecords(pos)
	p.Observation.dropDiscarded(pos)
}

// streamSettleErrors forgets the recovered errors before the boundary, for streamCommit.
func (p *Parser) streamSettleErrors() {
	// The recovered errors before the boundary were delivered and
	// collected, and no active call restores a longer prefix of them:
	// the start rule's call saved an empty one, and the element marks
	// are no longer active. Memo entries hold their errors as immutable
	// lists (recEntry), so clearing the record does not touch them.
	if cap(p.Recovered) <= streamRecoveryScratchMax {
		clear(p.Recovered[:cap(p.Recovered)])
		p.Recovered = p.Recovered[:0]
	} else {
		p.Recovered = nil
	}
	p.diagnosed, p.diagnosedSkip, p.diagnosedList = 0, 0, nil
	if p.strictSkipped {
		// The recovered error that the parse leaves out as equal to the strict pass's error is among
		// the forgotten ones: the lists of the later errors leave out none (dropStrict).
		p.StrictError = nil
	}
	if p.countsMemory() {
		// With a diagnostic limit, the tail counts the errors it keeps, and only memo entries
		// may still hold the originals, until the next prune recounts them (recountMemoHeld);
		// without one, Recovered keeps the errors and errs keeps counting them.
		p.Control.memoHeld = saturatingAdd(p.Control.memoHeld, p.Control.errs)
		p.Control.errs = 0
	}
}

// reportRecovered delivers the recovered errors committed since the last
// call to the diagnostic callback and the retained tail. It runs only at
// stream boundaries, which recoveries in abandoned alternatives never reach.
func (p *Parser) reportRecovered() error {
	s := p.Stream
	if s.diagnostic == nil && s.tail.limit == 0 {
		return nil
	}
	return p.deliverRecovered()
}

// reportError delivers the recovered error original to the diagnostic callback, as a copy that the
// callback owns, and to the retained tail, which keeps the strict pass's error (StrictError) apart:
// the recovery pass reports it before any other.
func (p *Parser) reportError(original *sxirvalue.SyntaxError) error {
	s := p.Stream
	p.Control.Check()
	if s.diagnostic != nil {
		e := *original
		e.Expected = append([]string(nil), e.Expected...)
		e.Messages = append([]string(nil), e.Messages...)
		if err := s.diagnostic(&e); err != nil {
			return err
		}
	}
	switch {
	case s.tail.limit == 0:
	case original == p.StrictError:
		s.tail.addStrict(original)
	default:
		s.tail.add(original)
	}
	p.Control.Check()
	return nil
}

// Keep only small recovery scratch slices across stream elements. The
// diagnostic tail, not this scratch, owns committed errors.
const streamRecoveryScratchMax = 16

// streamDiagnosticTail is populated only at stream boundaries. The ring
// avoids shifting a large tail for each committed recovery.
type streamDiagnosticTail struct {
	limit int
	// strict is the strict pass's error once the stream has reported it (addStrict). It counts as one
	// of the limit errors and is never dropped, so that the parse reports it first.
	strict *sxirvalue.SyntaxError
	// errors is the ring of the latest other errors, at most room of them.
	errors          sxirvalue.SyntaxErrors
	head            int
	total           uint64
	dropped         uint64
	truncated       bool
	countsSaturated bool
	// bytes counts the retained errors (syntaxErrorSize), for the memory limit.
	bytes uint64
}

// addStrict adds the error e of the strict pass, the first diagnostic of the recovery pass of a stream,
// before any other error. The tail retains it whatever follows.
func (t *streamDiagnosticTail) addStrict(e *sxirvalue.SyntaxError) {
	t.strict = e
	t.bytes += syntaxErrorSize(e)
	t.count()
}

// room returns the number of errors that the ring holds: limit, less the strict pass's error.
func (t *streamDiagnosticTail) room() int {
	if t.strict != nil {
		return t.limit - 1
	}
	return t.limit
}

// count counts an error of the stream in total.
func (t *streamDiagnosticTail) count() {
	if t.total == math.MaxUint64 {
		t.countsSaturated = true
	} else {
		t.total++
	}
}

func (t *streamDiagnosticTail) add(e *sxirvalue.SyntaxError) {
	t.count()
	room := t.room()
	if len(t.errors) < room {
		t.bytes += syntaxErrorSize(e)
		t.errors = append(t.errors, e)
		return
	}
	t.truncated = true
	if t.dropped == math.MaxUint64 {
		t.countsSaturated = true
	} else {
		t.dropped++
	}
	if room == 0 {
		return // the strict pass's error takes the only place
	}
	t.bytes += syntaxErrorSize(e) - syntaxErrorSize(t.errors[t.head])
	t.errors[t.head] = e
	t.head++
	if t.head == room {
		t.head = 0
	}
}

func (t *streamDiagnosticTail) result(p *Parser) error {
	p.Control.Check()
	if t.strict == nil && len(t.errors) == 0 {
		return nil
	}
	ordered := t.errors
	if t.strict != nil || t.head != 0 {
		ordered = make(sxirvalue.SyntaxErrors, 0, len(t.errors)+1)
		if t.strict != nil {
			ordered = append(ordered, t.strict)
		}
		ordered = append(append(ordered, t.errors[t.head:]...), t.errors[:t.head]...)
		p.Control.Check()
	}
	if !t.truncated {
		return ordered
	}
	return &sxirvalue.TruncatedSyntaxErrors{Errors: ordered, Total: t.total, Dropped: t.dropped, CountsSaturated: t.countsSaturated}
}

var errIteratorStop = errors.New("stream iterator stopped")

// StreamPull advances a stream parse synchronously to one committed element
// at a time. The standard library pull coroutine has no independently
// scheduled producer.
//
// StreamPull is for generated parsers; not a stable API.
type StreamPull[T any] struct {
	next     func() (T, bool)
	stop     func()
	terminal bool
	err      error
}

// IterateStream validates the options of a stream entry point of grammar g and returns a
// lazy iterator over the elements that run passes to emit.
//
// IterateStream is for generated parsers; not a stable API.
func IterateStream[T any](g *grammar, opts []sxirruntime.ParseOption, run func(emit func(T) error) error) (*StreamPull[T], error) {
	if err := validateStream(g, opts); err != nil {
		return nil, err
	}
	it := &StreamPull[T]{}
	it.next, it.stop = iter.Pull(func(yield func(T) bool) {
		it.err = run(emitTo(yield))
	})
	return it, nil
}

// IterateNodes validates the options of a stream entry point of grammar g and returns a lazy
// iterator over the nodes that run passes to emit.
//
// IterateNodes is for generated parsers; not a stable API.
func IterateNodes(g *grammar, opts []sxirruntime.ParseOption, run func(emit func(sxirvalue.Node) error) error) (*sxirruntime.StreamIterator, error) {
	if err := validateStream(g, opts); err != nil {
		return nil, err
	}
	return sxirruntime.NewStreamIterator(func(yield func(sxirvalue.Node) bool) error { return run(emitTo(yield)) }), nil
}

// validateStream validates the options of a stream entry point of grammar g.
func validateStream(g *grammar, opts []sxirruntime.ParseOption) error {
	_, err := resolveEntryOptions(g, opts, true)
	return err
}

// emitTo returns the emit function of a stream parse that passes each element to yield, and stops
// the parse once yield returns false.
func emitTo[T any](yield func(T) bool) func(T) error {
	return func(v T) error {
		if !yield(v) {
			return errIteratorStop
		}
		return nil
	}
}

func (it *StreamPull[T]) Next() (v T, ok bool, err error) {
	if it.terminal {
		return v, false, it.err
	}
	defer func() {
		if x := recover(); x != nil {
			// Pull propagates the original caller panic after the parser unwinds.
			it.terminal = true
			it.next, it.stop = nil, nil
			panic(x)
		}
	}()
	v, ok = it.next()
	if ok {
		return v, true, nil
	}
	it.terminal = true
	it.next, it.stop = nil, nil
	return v, false, it.err
}

func (it *StreamPull[T]) Close() {
	if it.terminal {
		return
	}
	it.terminal = true
	stop := it.stop
	it.next, it.stop = nil, nil
	defer func() { it.err = sxirruntime.ErrStreamClosed }()
	stop()
}

// streamDiscard discards the input before keep, the unit before a commit point (streamCommit),
// which stays for a line start test there. The window holds read-ahead input, so it is compacted only
// once at least half of it can go. The commit point keep+1, a character boundary, becomes the floor
// of the conversions and the reference of lines and columns.
func (p *Parser) streamDiscard(keep int) {
	s := p.Stream
	n := keep - s.base
	if n <= 0 || 2*n < len(s.bs) {
		return
	}
	floor := keep + 1
	s.baseLine, s.baseCol = p.streamLineCol(floor)
	s.lineRef = floor
	// Drop the line starts up to the floor; streamLineCol has scanned up to it.
	k, _ := slices.BinarySearch(s.nlStarts, floor+1)
	s.nlStarts = s.nlStarts[:copy(s.nlStarts, s.nlStarts[k:])]
	if p.unit == sxirinput.CodePoints {
		m := streamMark{floor, p.streamPosition(floor)}
		k := 0
		for k < len(s.marks) && s.marks[k].off <= floor {
			k++
		}
		s.marks = append(s.marks[:1], s.marks[k:]...)
		s.marks[0] = m
		if s.cur.off < floor {
			s.cur = m
		}
	}
	s.bs = s.bs[:copy(s.bs, s.bs[n:])]
	s.base = keep
}

// pruneStreamMemo discards the memo entries before pos and makes pos the floor of the memo, below
// which lookups find nothing and stores keep nothing. The strict entries that a recovery pass reads
// (Parser.strictMemo) before pos go too, as the pass reads none there.
func (p *Parser) pruneStreamMemo(pos int) {
	s := p.Stream
	k := pos - s.memoBase
	if k <= 0 {
		return
	}
	p.memo.prune(k)
	s.memoBase = pos
	if t, n := p.strictMemo, pos-p.strictBase; t != nil && n > 0 {
		t.prune(n)
		p.strictBase = pos
	}
	p.releaseAtPrune(pos)
}

// prune discards the entries of the first k slots of the table, which then starts at the slot after
// them.
func (t *memoTable) prune(k int) {
	for _, head := range t.slots[:min(k, len(t.slots))] {
		for e := head; e != nil; {
			next := e.next
			e.node = nil
			e.clear()
			e.next, t.free = t.free, e
			e = next
		}
	}
	// The slots of the pruned positions are returned; the entries go to the free list, whose
	// reuse is not charged again.
	t.memBytes -= min(t.memBytes, uint64(min(k, len(t.slots)))*ptrBytes)
	if k >= len(t.slots) {
		clear(t.slots)
		t.slots = t.slots[:0]
	} else {
		n := copy(t.slots, t.slots[k:])
		clear(t.slots[n:])
		t.slots = t.slots[:n]
	}
	if t.index != nil {
		moved := make(map[int]memoIndex[memoEntry], len(t.index))
		t.indexBytes = 0
		for at, ix := range t.index {
			if at >= k {
				moved[at-k] = ix
				t.indexBytes += indexBytes(ix)
			}
		}
		t.index = moved
	}
}

// streamLoaded returns the offset of the end of the input read so far.
func (s *streamInput) loaded() int {
	return s.base + len(s.bs)
}

// streamFill reads the input up to just before the offset n and reports whether
// it is available. Once the required amount has been read, it reads only what
// is already buffered and does not wait for more. In code points the offset n-1
// is a character boundary, the start of the character that the parse reads, so
// that the parse demands the units through that character whatever its size.
func (p *Parser) streamFill(n int) bool {
	s := p.Stream
	u := n
	if p.unit == sxirinput.CodePoints && n > p.posFast &&
		(p.units.adaptive && p.units.passBudget(uint64(n)) > p.units.limit || s.maxInput > 0 && n > s.maxInput) {
		// A character is at least one byte, so the units demanded are at most n: only a demand
		// that n would raise the budget for or fail is counted.
		u = p.streamPosition(n-1) + 1
	}
	p.unitsDemand(u)
	ok := p.streamFillTo(n)
	if max := s.maxInput; max > 0 && u > max {
		// The outcome does not depend on how the reader chunks the stream: the parser needed the
		// unit at MaxInput and the stream holds it. The stream holds the units through u unless
		// it ended, and then all its characters are decided.
		loaded := u
		if !ok {
			loaded = p.streamUnits(s.loaded())
		}
		if loaded > max {
			panic(fatal{err: &sxirruntime.LimitError{Kind: sxirruntime.LimitInput, Limit: uint64(max), Requested: uint64(min(u, loaded)), Pass: p.pass}})
		}
	}
	if p.unit == sxirinput.CodePoints && n > maxInputUnits && s.loaded() > maxInputUnits {
		// Offsets are as narrow as positions: a stream in code points whose UTF-8 is longer than
		// the longest input fails on the unit past it, whatever its characters.
		panic(fatal{err: &sxirruntime.LimitError{Kind: sxirruntime.LimitInput, Limit: maxInputUnits, Requested: uint64(min(n, s.loaded())), Encoding: "UTF-8", Pass: p.pass}})
	}
	return ok
}

// streamUnits returns the units of the stream's input before the offset off, a character boundary.
func (p *Parser) streamUnits(off int) int {
	if p.unit == sxirinput.Bytes || off <= p.posFast {
		return off
	}
	return p.streamPosition(off)
}

// streamFillTo loads the stream up to the offset n and reports whether it holds it; a failed reader
// ends the parse with its error once the stream needs a byte past those it holds.
func (p *Parser) streamFillTo(n int) bool {
	s := p.Stream
	for s.loaded() < n && !s.settled() {
		p.streamRead()
	}
	if s.failed != nil && s.loaded() < n {
		panic(fatal{s.failed})
	}
	return s.loaded() >= n
}

// streamRead reads a byte of the reader, waiting for it, and the bytes that the reader holds
// already, into the window. An error of the reader in code points waits in failed (streamFillTo).
func (p *Parser) streamRead() {
	p.Control.Check()
	s := p.Stream
	b, err := s.reader.ReadByte()
	if err == io.EOF {
		s.eof = true
		return
	} else if err != nil && p.unit == sxirinput.CodePoints {
		s.failed = err
		return
	} else if err != nil {
		panic(fatal{err})
	}
	from := len(s.bs)
	s.bs = append(s.bs, b)
	if k := s.reader.Buffered(); k > 0 {
		held, _ := s.reader.Peek(k)
		s.bs = append(s.bs, held...)
		_, _ = s.reader.Discard(k)
	}
	if posASCIIPrefix && s.ascii == s.base+from {
		i := from
		for i < len(s.bs) && s.bs[i] < utf8.RuneSelf {
			i++
		}
		s.ascii = s.base + i
		if p.unit == sxirinput.CodePoints {
			p.setFast(s.ascii)
		}
	}
}

// streamPosition returns the position in code points of the offset off of the stream, in the input
// before the streaming repetition or at or after the floor of the conversions: the number of characters that start before it, each byte that is
// not part of a valid UTF-8 sequence counting as one, as decoding counts them. An offset past the
// input counts the end of the input as the unit at its position.
func (p *Parser) streamPosition(off int) int {
	s := p.Stream
	if end := s.loaded(); off > end {
		return p.streamPosition(end) + off - end
	}
	if len(s.marks) == 0 {
		s.marks = append(s.marks, streamMark{})
	}
	if off <= s.ascii {
		return off
	}
	if off <= len(s.prefix.src) {
		return s.prefix.position(off)
	}
	from := s.cur
	if off < from.off {
		k, _ := slices.BinarySearchFunc(s.marks, off+1, func(m streamMark, t int) int { return m.off - t })
		if k == 0 {
			panic(fatal{fmt.Errorf("internal error: the position of offset %d before the commit point %d", off, s.marks[0].off)})
		}
		from = s.marks[k-1]
	}
	i, n := from.off, from.pos
	for i < off {
		b := s.bs[i-s.base:]
		size := 1
		if b[0] >= utf8.RuneSelf {
			if !s.eof && !utf8.FullRune(b) {
				// A character that the stream has not decided yet starts before off: the parse
				// reads at boundaries only and has examined it whole, so it ends at or past off.
				return n + 1
			}
			_, size = utf8.DecodeRune(b)
		}
		i += size
		n++
		if last := s.marks[len(s.marks)-1]; i-last.off >= posBlock && i > last.off {
			s.marks = append(s.marks, streamMark{i, n})
		}
	}
	// i is the first boundary at or after off; no character starts in [off, i).
	if i >= s.cur.off {
		s.cur = streamMark{i, n}
	}
	return n
}

// streamOffset returns the offset of the position pos in code points of the stream, the inverse of
// streamPosition: a position past the input loaded is as far past its end; a position before the
// floor of the conversions has an offset before it.
func (p *Parser) streamOffset(pos int) int {
	s := p.Stream
	if len(s.marks) == 0 {
		s.marks = append(s.marks, streamMark{})
	}
	from := s.cur
	if pos < from.pos {
		k, _ := slices.BinarySearchFunc(s.marks, pos+1, func(m streamMark, t int) int { return m.pos - t })
		if k == 0 {
			return s.marks[0].off - 1
		}
		from = s.marks[k-1]
	}
	i, n, end := from.off, from.pos, s.loaded()
	for n < pos && i < end {
		size := 1
		if b := s.bs[i-s.base:]; b[0] >= utf8.RuneSelf {
			_, size = utf8.DecodeRune(b)
		}
		i += size
		n++
	}
	if n < pos {
		// A position past the loaded input, as streamPosition counts it.
		return end + pos - n
	}
	return min(i, end)
}

// settled reports whether the stream has read all it can: at the end of the input, or once the reader
// of a stream in code points has failed.
func (s *streamInput) settled() bool { return s.eof || s.failed != nil }

// streamMore reads more of the stream to complete a character that starts in the bytes it holds:
// the end of the input decides the character as its bytes are, and a failed reader ends the parse
// with its error, since the bytes after the character decide it.
func (p *Parser) streamMore() {
	if f := p.Stream.failed; f != nil {
		panic(fatal{f})
	}
	p.streamRead()
}

// streamPeek is peek on a stream. A complete character never waits for more
// input; an incomplete UTF-8 prefix waits for more bytes or the end of input.
func (p *Parser) streamPeek() (rune, int, bool) {
	s := p.Stream
	if p.Pos < s.base || !p.streamFill(p.Pos+1) {
		return 0, 0, false
	}
	b := s.bs[p.Pos-s.base:]
	if b[0] < utf8.RuneSelf {
		return rune(b[0]), 1, true
	}
	for !s.eof && !utf8.FullRune(b) {
		p.streamMore()
		b = s.bs[p.Pos-s.base:]
	}
	r, size := utf8.DecodeRune(b)
	return r, size, true
}

// The traced forms of the reads below are what the traced rule bodies call: an observed parse
// reports the exact examined end of every call, and a stream records it only in them, so that
// the plain bodies of a stream parse read as they would without observability. Outside a stream
// each one is the plain read, which records the examined end of a parse that tracks it.

// PeekTraced is Peek in a traced rule body.
//
// PeekTraced is for generated parsers; not a stable API.
func (p *Parser) PeekTraced() (rune, int, bool) {
	if p.Stream == nil {
		return p.Peek()
	}
	r, size, ok := p.streamPeek()
	end := p.Pos + size
	if !ok {
		end = p.Pos + 1
	} else if size == 1 && r == utf8.RuneError {
		end = p.readEndBytes(p.Stream.bs[p.Pos-p.Stream.base:], p.Pos, size)
	}
	p.documentTouch(end)
	return r, size, ok
}

// MatchLiteralTraced is MatchLiteral in a traced rule body.
//
// MatchLiteralTraced is for generated parsers; not a stable API.
func (p *Parser) MatchLiteralTraced(rs []rune, text string, desc ExpID, build bool) (*valueimpl.Node, bool) {
	if p.Stream == nil {
		return p.MatchLiteral(rs, text, desc, build)
	}
	return p.streamMatchLiteralTraced(rs, text, desc, build, false)
}

// MatchLiteralReplacementTraced is MatchLiteralReplacement in a traced rule body.
//
// MatchLiteralReplacementTraced is for generated parsers; not a stable API.
func (p *Parser) MatchLiteralReplacementTraced(rs []rune, text string, desc ExpID, build bool) (*valueimpl.Node, bool) {
	if p.Stream == nil {
		return p.MatchLiteralReplacement(rs, text, desc, build)
	}
	return p.streamMatchLiteralTraced(rs, text, desc, build, true)
}

// streamMatchLiteralTraced is MatchLiteralTraced on a stream, and MatchLiteralReplacementTraced with
// replacement, which says that the literal has U+FFFD.
func (p *Parser) streamMatchLiteralTraced(rs []rune, text string, desc ExpID, build, replacement bool) (*valueimpl.Node, bool) {
	start := p.Pos
	if p.unit == sxirinput.Bytes {
		for i := 0; i < len(text); i++ {
			if c, ok := p.streamByte(p.Pos); !ok || c != text[i] {
				p.documentTouch(p.Pos + 1)
				p.Pos = start
				if replacement {
					return p.matchReplacementLiteralTraced(rs, text, desc, build)
				}
				p.Expect(start, desc)
				return nil, false
			}
			p.Pos++
		}
	} else {
		// In code points the parse reads each character whole, as a literal compares it.
		for _, r := range rs {
			got, size, end, ok := p.decodeChar()
			if !ok || got != r {
				p.documentTouch(end)
				p.Pos = start
				p.Expect(start, desc)
				return nil, false
			}
			p.Pos += size
		}
	}
	p.documentTouch(p.Pos)
	if !build {
		return nil, true
	}
	return p.buildNode(valueimpl.NewString(valueimpl.MatchKind, p.At(start), p.At(p.Pos), p.LiteralText(start, text), valueimpl.FlagFresh|valueimpl.FlagTerminal)), true
}

// matchReplacementLiteralTraced is matchReplacementLiteral on a stream in a traced rule body.
func (p *Parser) matchReplacementLiteralTraced(rs []rune, text string, desc ExpID, build bool) (*valueimpl.Node, bool) {
	start := p.Pos
	for _, want := range rs {
		size, ok := p.MatchCharTraced(want, false)
		if !ok {
			p.Expect(start, desc)
			p.Pos = start
			return nil, false
		}
		p.Pos += size
	}
	if !build {
		return nil, true
	}
	return p.buildNode(valueimpl.NewString(valueimpl.MatchKind, p.At(start), p.At(p.Pos), p.LiteralText(start, text), valueimpl.FlagFresh|valueimpl.FlagTerminal)), true
}

// MatchLiteralFoldTraced is MatchLiteralFold in a traced rule body.
//
// MatchLiteralFoldTraced is for generated parsers; not a stable API.
func (p *Parser) MatchLiteralFoldTraced(rs []rune, desc ExpID, build bool) (*valueimpl.Node, bool) {
	if p.Stream == nil {
		return p.MatchLiteralFold(rs, desc, build)
	}
	start := p.Pos
	for _, want := range rs {
		size, ok := p.MatchCharTraced(want, true)
		if !ok {
			p.Expect(start, desc)
			return nil, false
		}
		p.Pos += size
	}
	if !build {
		return nil, true
	}
	return p.buildNode(valueimpl.NewString(valueimpl.MatchKind, p.At(start), p.At(p.Pos), p.Text(start, p.Pos), valueimpl.FlagFresh|valueimpl.FlagTerminal)), true
}

// AtLineEndTraced is AtLineEnd in a traced rule body.
//
// AtLineEndTraced is for generated parsers; not a stable API.
func (p *Parser) AtLineEndTraced() bool {
	if p.Stream == nil {
		return p.AtLineEnd()
	}
	p.documentTouch(p.Pos + 1)
	return p.lineEnd()
}

// readEndBytes is readEnd for the loaded bytes b of a stream.
func (p *Parser) readEndBytes(b []byte, pos, size int) int {
	if p.unit == sxirinput.CodePoints {
		return pos + size
	}
	return decodedEndBytes(b, pos, size)
}

// decodedEndBytes is decodedEnd for the loaded bytes b of a stream.
func decodedEndBytes(b []byte, pos, size int) int {
	if size > 1 {
		return pos + size
	}
	k := 1
	for k <= len(b) && !utf8.FullRune(b[:k]) {
		k++
	}
	return pos + k
}

// streamByte returns the byte at position i (Bytes).
func (p *Parser) streamByte(i int) (byte, bool) {
	s := p.Stream
	if i < s.base || !p.streamFill(i+1) {
		return 0, false
	}
	return s.bs[i-s.base], true
}

// streamMatchLiteral is MatchLiteral on a stream, and MatchLiteralReplacement with replacement,
// which says that the literal has U+FFFD. It reads only as far as the literal matches.
func (p *Parser) streamMatchLiteral(rs []rune, text string, desc ExpID, build, replacement bool) (*valueimpl.Node, bool) {
	start := p.Pos
	if p.unit == sxirinput.Bytes {
		for i := 0; i < len(text); i++ {
			if c, ok := p.streamByte(p.Pos); !ok || c != text[i] {
				p.Pos = start
				if replacement {
					return p.matchReplacementLiteral(rs, text, desc, build)
				}
				p.Expect(start, desc)
				return nil, false
			}
			p.Pos++
		}
	} else {
		// In code points the parse reads each character whole, as a literal compares it.
		for _, r := range rs {
			got, size, _, ok := p.decodeChar()
			if !ok || got != r {
				p.Pos = start
				p.Expect(start, desc)
				return nil, false
			}
			p.Pos += size
		}
	}
	if !build {
		return nil, true
	}
	return p.buildNode(valueimpl.NewString(valueimpl.MatchKind, p.At(start), p.At(p.Pos), p.LiteralText(start, text), valueimpl.FlagFresh|valueimpl.FlagTerminal)), true
}

// streamAtLineStart reports whether a line starts at the position. The unit before it was read
// when the parse advanced over it, and a commit keeps it in the window; a line feed is one byte, so
// that byte decides it in either unit.
func (p *Parser) streamAtLineStart() bool {
	if p.Pos == 0 {
		return true
	}
	s := p.Stream
	i := p.Pos - 1
	return i >= s.base && i < s.loaded() && s.bs[i-s.base] == '\n'
}

// streamAtEnd is AtEnd on a stream. In code points the test examines the character at the position,
// whose slot is decided only by its bytes up to the first that completes it or makes it invalid
// (spec/runtime/documents.md, Slots), so it reads the character whole, as decodeChar does: the examined
// end that a stream reports then never claims input that the reader has not delivered.
func (p *Parser) streamAtEnd() bool {
	if !p.streamFill(p.Pos + 1) {
		return true
	}
	if s := p.Stream; p.unit == sxirinput.CodePoints && p.Pos >= s.base {
		for !s.eof && !utf8.FullRune(s.bs[p.Pos-s.base:]) {
			p.streamMore()
		}
	}
	return false
}

// rangeText is node.rangeText: the input of the range [start, end) of positions of a node. In a stream
// whose parse counts logical compute units, the text of a node is an event of one unit for each
// position unit of its result (spec/runtime/parsing.md, Compute Units), which it counts before it makes the text. In a
// stream, a range that begins before the last commit point, whose input the stream need not hold,
// ends the parse with an internal error: the checker rejects every grammar that takes such a text
// (spec/runtime/streaming.md, Positions and Text).
func (p *Parser) rangeText(start, end int) string {
	if s := p.Stream; s != nil && !s.whole {
		if p.offsetOf(start) < s.textFloor {
			panic(fatal{fmt.Errorf("internal error: the text of [%d, %d) begins before the commit point %d", start, end, s.textFloor)})
		}
		p.unitsSized(end - start)
	}
	return p.positionText(start, end)
}

// positionText returns the text of the input in the range [start, end) of positions.
func (p *Parser) positionText(start, end int) string {
	return p.Text(p.offsetOf(start), p.offsetOf(end))
}

// heldText is node.heldText: the text that the terminal node n holds, and whether it holds one. In a
// stream, the text that text takes from a string node is the event that rangeText counts, of the
// width of the node's range; an error node, whose text is the input of its range, counts there.
func (p *Parser) heldText(n *valueimpl.Node) (string, bool) {
	d := D(valueimpl.Target(n))
	if d.Terminal() && p.Stream != nil && !p.Stream.whole && p.units.on && shape(n) != valueimpl.ShapeError {
		p.unitsSized(int(d.End - d.Start))
	}
	return d.Text(), d.Terminal()
}

// streamText returns owned text between the offsets start and end, cut at the last commit point
// (textFloor) whatever input before it the buffer still holds. In code points it is the decoding of
// the input, with U+FFFD for each invalid byte.
func (p *Parser) streamText(start, end int) string {
	s := p.Stream
	start, end = max(start, s.textFloor), max(end, s.textFloor)
	if start == end {
		return ""
	}
	c := &s.text
	if start >= c.base && end <= c.end && c.source != "" {
		return c.source[start-c.base : end-c.base]
	}
	// Do not read ahead for text or repeatedly copy tiny reader fragments.
	// Oversized ranges are copied on their own.
	if end-start > streamTextChunk || s.loaded()-start < 64 {
		return p.streamCopy(start, end)
	}
	snapEnd := start + min(streamTextChunk, s.loaded()-start)
	if p.unit == sxirinput.CodePoints {
		// The snapshot ends before a character that the chunk cuts, and holds valid UTF-8 only, so
		// that the text of a range in it is its slice.
		b := s.bs[start-s.base : snapEnd-s.base]
		for k := len(b) - 1; k >= 0 && k >= len(b)-utf8.UTFMax; k-- {
			if utf8.RuneStart(b[k]) {
				if !utf8.FullRune(b[k:]) {
					snapEnd = start + k
				}
				break
			}
		}
		if end > snapEnd || !utf8.Valid(s.bs[start-s.base:snapEnd-s.base]) {
			return p.streamCopy(start, end)
		}
	}
	*c = streamTextSnapshot{base: start, end: snapEnd, source: p.streamCopy(start, snapEnd)}
	return c.source[:end-start]
}

// streamCopy copies the loaded text between the offsets start and end, decoded in code points.
func (p *Parser) streamCopy(start, end int) string {
	s := p.Stream
	b := s.bs[start-s.base : end-s.base]
	text := ""
	if p.unit == sxirinput.Bytes || utf8.Valid(b) {
		text = string(b)
	} else {
		var w strings.Builder
		w.Grow(len(b) + 2*len(b)/3)
		for len(b) > 0 {
			r, size := utf8.DecodeRune(b)
			w.WriteRune(r)
			b = b[size:]
		}
		text = w.String()
	}
	p.chargeValueBytes(len(text))
	return text
}

// streamLineCol returns the line and column of the offset pos, counted from the commit point
// that last discarded input (lineRef), the column in the unit.
func (p *Parser) streamLineCol(pos int) (int, int) {
	s := p.Stream
	if s.eof && s.base == 0 {
		// The whole input is loaded: look the line up in a table of line starts, built on first
		// use, instead of scanning for each error.
		if s.lines == nil {
			s.lines = []int{0}
			for i, b := range s.bs {
				if b == '\n' {
					s.lines = append(s.lines, i+1)
				}
			}
		}
		pos = min(pos, s.loaded())
		lo, hi := 0, len(s.lines) // the number of line starts at or before pos
		for lo < hi {
			if m := int(uint(lo+hi) >> 1); s.lines[m] <= pos {
				lo = m + 1
			} else {
				hi = m
			}
		}
		return lo, p.streamUnitsIn(s.lines[lo-1], pos) + 1
	}
	// A stream window: scan each byte once, whatever the order of the queries, and look the
	// offset up in the line starts found so far. A line feed is one byte in either unit.
	pos = max(min(pos, s.loaded()), s.lineRef)
	s.nlScanned = max(s.nlScanned, s.base)
	for ; s.nlScanned < pos; s.nlScanned++ {
		if s.bs[s.nlScanned-s.base] == '\n' {
			s.nlStarts = append(s.nlStarts, s.nlScanned+1)
		}
	}
	// k is the number of line starts at or before pos.
	k, _ := slices.BinarySearch(s.nlStarts, pos+1)
	if k == 0 {
		return s.baseLine, s.baseCol + p.streamUnitsIn(s.lineRef, pos)
	}
	return s.baseLine + k, p.streamUnitsIn(s.nlStarts[k-1], pos) + 1
}

// streamUnitsIn returns the units of the stream's input between the offsets start and end, both
// character boundaries at or after the floor of the conversions.
func (p *Parser) streamUnitsIn(start, end int) int {
	if p.unit == sxirinput.Bytes || end <= p.posFast {
		return end - start
	}
	return p.streamPosition(end) - p.position(start)
}
