package state

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// ParseOptions holds per-parse settings.
type ParseOptions struct {
	// MissingTokens bounds attempted #missing insertions. Zero disables insertion.
	// Prefix parsing rejects a positive limit.
	MissingTokens int
	// Context cooperatively interrupts this invocation. Nil means no cancellation.
	Context context.Context
	// Limits bound the cost of the parse, the length of its input and the nesting of its recursive
	// rule calls (DepthLimit).
	Limits runtime.Limits
	// Unit is the position unit. Matching is done per code point regardless of the unit.
	Unit input.PositionUnit
	// Backend is the backend that runs the parse.
	Backend Backend
	// Recognize checks only whether the input conforms to the grammar and reports syntax errors,
	// without building a tree (the resulting node is nil). Actions are not evaluated, so runtime
	// errors in actions are not reported. Values of captures referenced by predicates are still
	// built.
	Recognize bool
	// Trace, if not nil, receives an event at the start and at the end of every rule call (see
	// TraceEvent). Tracing does not change the result of the parse.
	Trace func(TraceEvent)
	// Profiles record the rule calls of the parse (see instrument.ProfileRecorder): each records an event
	// before Trace handles it. A profiled parse is traced (Traced).
	Profiles []*instrument.Profile
	// TraceSelection, if not nil, limits the events that Trace receives. It is nil for a parse that
	// selects no events, so that the selection costs an unobserved parse one pointer of options.
	TraceSelection *TraceSelection
	// DiagnosticCallback receives committed recoveries during stream parsing, immediately before
	// the corresponding element. It is invalid for batch parses and Documents.
	DiagnosticCallback func(*value.SyntaxError) error
	// DiagnosticLimit retains only the latest committed stream recoveries when positive.
	// DiagnosticLimitSet records an explicit zero limit, which is stream-only too.
	DiagnosticLimit    int
	DiagnosticLimitSet bool
	// ComputeReport, if not nil, receives the compute units that the parse spent when it ends
	// (runtime.WithComputeReport). A parse with it has a budget control, which counts them.
	ComputeReport *uint64
	// Expectations records the expectations of syntax errors: what was expected at the farthest
	// failure and the messages of @error. Without it, a syntax error has the farthest failure
	// position, no expectations and no messages. A Document fixes it at construction.
	Expectations bool
	// ContextMemoOff evaluates again every call of a rule of a left-recursion cycle where a leader
	// grows, instead of reusing a result (Parser.ContextMemoOff): the reference that tests compare
	// the dependency memo with.
	ContextMemoOff bool
	// Tune holds the test-only settings of the parse (Tuning). Only tests set it, and
	// the zero value selects the defaults.
	Tune Tuning
	// ContextMemoExamined puts the examined range into the identities of growth steps and the
	// outcomes of lookaheads in a context, as a Document parse does (Parser.ContextMemoExamined): with
	// it, tests check the dependency memo of a parse that compares ranges without a Document.
	ContextMemoExamined bool
}

// TraceSelection selects the events of a parse that the trace function receives
// (instrument.TraceSelection).
type TraceSelection = instrument.TraceSelection

// Traced reports whether the parse reports its rule calls: to a trace function or to profiles.
func (o ParseOptions) Traced() bool {
	return o.Trace != nil || len(o.Profiles) > 0
}

// DefaultMaxDepth is the default limit on call nesting depth, on every backend
// (limits.DefaultMaxDepth).
const DefaultMaxDepth = limits.DefaultMaxDepth

// DepthLimit returns the rule call nesting limit that the options set for backend b: the Depth
// limit, or DefaultMaxDepth for zero. Unlimited is accepted only by BytecodeIterative, whose call
// stack is on the heap; the other backends nest calls on the goroutine stack, which would
// overflow first.
func DepthLimit(o ParseOptions, b Backend) (int, error) {
	switch d := o.Limits.Depth; {
	case d == runtime.Unlimited && b != BytecodeIterative:
		return 0, fmt.Errorf("an unlimited depth needs the bytecode-iterative backend: %s nests rule calls on the goroutine stack", b)
	case d == runtime.Unlimited || d > math.MaxInt:
		return math.MaxInt, nil
	case d > 0:
		return int(d), nil
	}
	return DefaultMaxDepth, nil
}

// Input is the parser's input. Positions are in Unit, and the start of in or bs is at position
// base. When parsing a stream, more input is read from reader as needed and the committed part is
// discarded.
type Input struct {
	Control *BudgetControl // invocation-local; never retained by results
	// MaxInput, when positive, is the longest stream the parse accepts, in units: Fill fails the parse
	// when the parser needs a unit beyond it and the stream has one.
	MaxInput int
	Unit     input.PositionUnit
	Bs       []byte // the window: the input's bytes, in both units (positions are byte offsets)
	Base     int
	BaseLine int // line and column of base (1-based; columns in Unit)
	BaseCol  int
	// BaseChars is the number of characters before Base (CodePoints): the stream counts the characters
	// it discards, so a published position is BaseChars plus the characters of the window before it.
	BaseChars int
	// loadedChars counts the characters read so far, and charLimit is the byte offset of the character
	// MaxInput, the first one that the Input limit refuses, once it is read (charLimitSet).
	loadedChars  int
	charLimit    int
	charLimitSet bool
	// posCache is the converter of the window that the last Positions call took, keyed by the window.
	posCache    *valueimpl.Positions
	posCacheKey [3]int
	// index converts the offsets below the window of a stream under the code-point unit (indexTo).
	index  valueimpl.ByteIndex
	Reader *bufio.Reader // nil if the whole input has been read
	Eof    bool
	// Stream is set when the input is read from a stream, where the text of a node is an event
	// (RangeText).
	Stream bool

	// ReaderCommits is set for the input of a reader parse, whose top call runs in a committed frame
	// (BeginCommits).
	ReaderCommits bool
	// Floor is the lowest position that a read reaches in the window: Base, or in a reader parse the
	// unit before its commit point once it has one (readerCommits.dropBelow), whatever input below it
	// the window still holds. A read, a text or a line and column below it in a reader parse is
	// answered by the anchors (anchored) or ends the parse with the error of invalid bytecode.
	Floor int
	// anchored is the state of the commit points of a reader parse, set by BeginCommits; nil in every
	// other parse.
	anchored *readerCommits
	// keepLines makes an observed reader parse keep the line starts of the input that its watermark
	// drops, so that the lines and columns that its trace source answers stay exact (tracedLineCol).
	keepLines bool

	// ReaderCall distinguishes buffered reader execution from VM execution.
	ReaderCall   bool
	readerResult error // most recent caller Read result, before bufio defers its error
	// readerEnded records that the reader has returned io.EOF, which a Peek of the bufio.Reader
	// consumes: the bytes it still holds are decided, and no read follows.
	readerEnded bool
	// Src is the whole input as a string (unused for streams). If SrcOK, text returns substrings
	// of src without building new strings. Positions are byte offsets of the window in both units;
	// in code points a published position is converted through chars (charPositions). For input
	// containing invalid UTF-8, text in code points returns strings with U+FFFD substituted, so src
	// is not used: the first text decodes the whole input into dec, with its table decOffs indexed by
	// byte offset, and later texts slice it. decoded records that this was tried. A valid source is
	// SrcOK at any size, since its bytes are its text in both units; only an invalid source above
	// offsLimit builds the table decWide of int offsets, over dec.
	Src     string
	SrcOK   bool
	chars   *valueimpl.Positions
	dec     string
	decOffs []int32
	decWide []int
	decoded bool
	// Lines holds the positions where lines start, for lineCol on fully loaded input (built on
	// first use; nil until then).
	Lines      []int
	StreamText StreamTextSnapshot
	// TextFloor is the last commit point of a stream parse (stream.cutText), zero otherwise. No text of
	// a node begins before it (RangeText); Text cuts every range at it, whatever input before it is
	// still held, so the texts that a trace reads never depend on how the input arrives.
	TextFloor int
	// Only Documents use pieces. Batch and stream inputs retain their slices.
	Pieces *documentPieces
	// streamLines indexes the lines of a stream buffer for lineCol; it is made by the first error
	// of a stream parse, and is nil for every other input.
	streamLines *streamLines
}

// streamLines holds the positions after each newline in [Base, scanned) of a stream buffer, in
// ascending order, and scanned, the position up to which lineCol has scanned. Discard drops the
// entries up to the new base.
type streamLines struct {
	starts  []int
	scanned int
}

// offsLimit is the largest source whose offset table holds int32 offsets; a variable so that
// tests can exercise the wide table without gigabytes of input.
var offsLimit = 1<<31 - 1

// setSource records the whole input string s for use by text.
func (in *Input) setSource(s string) {
	in.Src, in.chars = s, nil
	in.dec, in.decOffs, in.decWide, in.decoded = "", nil, nil, false
	valid := in.Unit == input.Bytes || utf8.ValidString(s)
	in.SrcOK = valid
}

// charsOf returns the converter of the source, which holds the positions of the code-point unit.
func (in *Input) charsOf() *valueimpl.Positions {
	if in.chars == nil {
		in.chars = valueimpl.NewPositions(in.positionSource())
	}
	return in.chars
}

// Positions returns the converter of the source of a published result: the positions of the
// code-point unit, which the handles of the result convert byte offsets with. It is nil under the
// byte unit, where the offsets are the positions. The source is an immutable string, so the
// converter outlives the input's window, which later parses and edits reuse. A stream reports nil
// for now: its window holds only the bytes after its base, so a converter over it would be wrong.
func (in *Input) Positions() *valueimpl.Positions {
	if in.Unit == input.Bytes {
		return nil
	}
	if in.Reader != nil || in.Base != 0 {
		return in.streamPositions()
	}
	return valueimpl.NewPositions(in.positionSource())
}

// streamPositions returns the converter of the live window of a stream. It is rebuilt only when the
// window changes, and holds an immutable copy of the window, so the converter of a result outlives
// the window that later reads reuse.
func (in *Input) streamPositions() *valueimpl.Positions {
	key := [3]int{in.Base, in.Loaded(), in.BaseChars}
	if in.posCache == nil || in.posCacheKey != key {
		in.posCache = valueimpl.NewPositionsAt(in.Base, in.BaseChars, string(in.Bs), in.index)
		in.posCacheKey = key
	}
	return in.posCache
}

// positionSource returns the whole source as an immutable string of the code-point unit.
func (in *Input) positionSource() string {
	switch {
	case in.Pieces != nil:
		return in.Pieces.Text(0, in.Pieces.N)
	case in.SrcOK:
		return in.Src
	case in.Reader == nil && in.Base == 0 && in.Src != "":
		// The offsets of the parse are offsets of the source bytes, so the converter reads them as
		// they are: an invalid byte is one character of its own (normalizedString would replace it
		// with three bytes and shift every later offset).
		return in.Src
	}
	return string(in.Bs)
}

// charIndex returns the position of the byte offset off in the position unit of the parse: off
// itself in Bytes, and the character position in CodePoints. Every published position is one.
func (in *Input) charIndex(off int) int {
	switch {
	case in.Unit == input.Bytes:
		return off
	case DocumentPieceInput && in.Pieces != nil:
		return in.Pieces.positionOf(off)
	case in.Reader != nil || in.Base != 0:
		return in.streamPositions().PositionOf(off)
	}
	return in.charsOf().PositionOf(off)
}

// examinedUnits returns the position in the parse's unit of the end of the slots examined up to the
// byte offset hw, which is at most Loaded. The bytes examined by a decision reach hw from the
// character that made it: the leftmost character whose decoding ends at or past hw. Under CodePoints
// that character is the last slot examined, so the end is its position plus one. The bytes past its
// lead are not slots of their own, although decoding them is what decided it.
func (in *Input) examinedUnits(hw int) int {
	if in.Unit == input.Bytes {
		return hw
	}
	for s := max(hw-4, in.Floor); s < hw; s++ {
		if in.decisionEnd(s) >= hw {
			return in.charIndex(s) + 1
		}
	}
	return in.charIndex(hw)
}

// decisionEnd returns the byte offset that decoding the character at s examined up to: its end, or
// the byte that made it invalid (invalidLen), within the loaded input. It returns s when the input has
// no loaded byte at s.
func (in *Input) decisionEnd(s int) int {
	// Only the loaded bytes are read: Fill would read the reader and charge the budget, which an
	// examined position must not do.
	var buf [utf8.UTFMax]byte
	n := 0
	for n < len(buf) && s+n < in.Loaded() {
		b, ok := in.byteAt(s + n)
		if !ok {
			break
		}
		buf[n] = b
		n++
	}
	if n == 0 {
		return s
	}
	r, size := utf8.DecodeRune(buf[:n])
	if r == utf8.RuneError && size == 1 {
		return s + invalidLen(buf[:n])
	}
	return s + size
}

// HasIndex reports whether the input holds a lazily built index of its source: a converter of
// positions or an offset table of its decoded text. It is for the tests of the lazy conversions.
func (in *Input) HasIndex() bool {
	if DocumentPieceInput && in.Pieces != nil {
		return in.Pieces.HasIndex()
	}
	return in.chars != nil || in.decOffs != nil || in.decWide != nil
}

// Count returns the number of positions of the parse's unit in the loaded input: its bytes in Bytes,
// its characters in CodePoints.
func (in *Input) Count() int { return in.charIndex(in.Loaded()) }

// PositionOf returns the position of the parse's unit of the byte offset off (the inverse of ByteIndex).
func (in *Input) PositionOf(off int) int { return in.charIndex(off) }

// ByteIndex returns the byte offset of the position pos of the parse's unit (the inverse of charIndex).
func (in *Input) ByteIndex(pos int) int { return in.byteIndex(pos) }

// byteIndex is the inverse of charIndex: the byte offset of the position pos of the parse's unit.
// positionLoaded reports whether the position pos of the parse's unit lies within the input that is
// loaded: from the base of a stream's window (a position before it was discarded) to its end.
func (in *Input) positionLoaded(pos int) bool {
	switch {
	case in.Unit == input.Bytes:
		return in.Base <= pos && pos <= in.Loaded()
	case DocumentPieceInput && in.Pieces != nil:
		return true
	case in.Reader != nil || in.Base != 0:
		return in.BaseChars <= pos && in.streamPositions().Covers(pos)
	}
	return in.charsOf().Covers(pos)
}

func (in *Input) byteIndex(pos int) int {
	switch {
	case in.Unit == input.Bytes:
		return pos
	case DocumentPieceInput && in.Pieces != nil:
		return in.Pieces.byteOf(pos)
	case in.Reader != nil || in.Base != 0:
		return in.streamPositions().OffsetOf(pos)
	}
	return in.charsOf().OffsetOf(pos)
}

// Replace replaces the bytes [from, to) of a fully loaded input with text, and returns the change in
// its length in bytes. The positions of the caller are byte offsets: the caller converts a position of
// the parse's unit once, on entry. The source string and its offset table are spliced rather than
// rebuilt; the text is updated in place, since only the parser reads it (nodes refer to the source
// string, which is never modified). Under the code-point unit, text with invalid UTF-8 reads as U+FFFD.
func (in *Input) Replace(from, to int, text string) (delta int) {
	in.Lines = nil
	if in.Unit != input.Bytes && !utf8.ValidString(text) {
		text = string([]rune(text))
	}
	if DocumentPieceInput && in.Pieces != nil {
		return in.Pieces.Replace(from, to, text)
	}
	src := in.Src[:from] + text + in.Src[to:]
	if in.Unit == input.Bytes {
		in.Bs = slices.Replace(in.Bs, from, to, []byte(text)...)
	} else {
		in.Bs = append(in.Bs[:0], src...)
	}
	in.setSource(src)
	return len(text) - (to - from)
}

func NewInput(s string, unit input.PositionUnit) Input { return NewTextInput(s, unit, false) }

// NewTextInput returns the input s. If offsets is set (the parse will need token text), the
// offset table is built in the same pass as the decoding; otherwise it is built on demand.
func NewTextInput(s string, unit input.PositionUnit, offsets bool) Input {
	return newTextInputIn(s, unit, offsets, nil)
}

// newTextInputIn is NewTextInput with the buffers of sc, if not nil.
func newTextInputIn(s string, unit input.PositionUnit, offsets bool, sc *scratch) Input {
	in := Input{Unit: unit, Eof: true, BaseLine: 1, BaseCol: 1}
	if unit == input.Bytes {
		if sc != nil {
			in.Bs = append(sc.bytes[:0], s...)
		} else {
			in.Bs = []byte(s)
		}
		in.setSource(s)
		return in
	}
	// The window is the bytes of s in both units: a code point is decoded where the window holds it.
	if sc != nil {
		in.Bs = append(sc.bytes[:0], s...)
	} else {
		in.Bs = []byte(s)
	}
	in.setSource(s)
	return in
}

// NewParser returns a parser of the input s; offsets is as for NewTextInput.
func NewParser(prog *SharedProgram, s string, unit input.PositionUnit, offsets bool) *Parser {
	return &Parser{Prog: prog, Input: NewTextInput(s, unit, offsets), Memo: NewMemoTable(), MaxDepth: DefaultMaxDepth}
}

// scratch holds the buffers of a whole-input parse that nothing refers to once it returns: the
// decoded input, its offset table, the memo table and the stack of repetition values. Node text
// slices the input string itself, and errors are built before the parse returns.
type scratch struct {
	bytes []byte
	memo  MemoTable
	kids  []*valueimpl.Node
	cold  []runCold
	// frames is the capture-frame stack, with no frame taken.
	frames frameStack
}

// KeepBudget is the budget of the scratch that a parser keeps for later parses when its parse ends
// (keepBudget): MemoTable.Reset takes one.
type KeepBudget = keepBudget

// NewKeepBudget returns the whole budget of a parser that ends its parse.
func NewKeepBudget() *KeepBudget {
	b := newKeepBudget()
	return &b
}

// AcquirePooledParser separates scratch acquisition from input initialization,
// so a caller can arm release before controlled decoding can interrupt.
func AcquirePooledParser(prog *SharedProgram) *Parser {
	var sc *scratch
	if ScratchPools {
		sc, _ = prog.scratch.Get().(*scratch)
	}
	if sc == nil {
		sc = &scratch{}
	}
	p := &Parser{Prog: prog, Memo: &sc.memo, MaxDepth: DefaultMaxDepth, KidStack: sc.kids[:0], runCold: sc.cold, frameStack: sc.frames}
	p.Scratch = sc
	return p
}

// ReleaseScratch returns the buffers of a parser made by AcquirePooledParser for later parses.
func (p *Parser) ReleaseScratch() {
	p.Control = nil
	sc := p.Scratch
	if sc == nil {
		return
	}
	p.Scratch = nil
	if !ScratchPools {
		return
	}
	// What the parser keeps fits the budget, decided before it is cleared (keepBudget): the memo, the
	// working stacks, then the decoded input, which holds no pointers.
	b := newKeepBudget()
	sc.memo.Reset(&b)
	sc.kids = keepStack(&b, p.KidStack, ptrBytes)
	sc.cold = nil
	if b.keep(uint64(cap(p.runCold)) * uint64(unsafe.Sizeof(runCold{}))) {
		clear(p.runCold) // a table by site, which keeps its length
		sc.cold = p.runCold
	}
	// The capture-frame stack is a working stack: a parse that ended early (a limit, a stopped
	// stream) leaves frames taken, which reset gives back.
	sc.frames = frameStack{}
	if b.keep(uint64(p.frameStack.bytes)) {
		p.frameStack.reset()
		sc.frames = p.frameStack
	}
	sc.bytes = keepLarger(&b, p.Bs, sc.bytes, 1)
	p.Prog.scratch.Put(sc)
}

// keepStack returns the empty stack that the next parse starts with: s cleared over its capacity,
// whose earlier elements a parse may have left there, if it fits the budget b with elements of size
// bytes, and nil otherwise.
func keepStack[T any](b *keepBudget, s []T, size uint64) []T {
	if !b.keep(uint64(cap(s)) * size) {
		return nil
	}
	clear(s[:cap(s)])
	return s[:0]
}

// keepLarger returns the empty buffer of pointer-free elements of size bytes that the next parse
// starts with: the larger of used, the parse's, and kept, the one kept before, if it fits the budget
// b, and nil otherwise.
func keepLarger[T any](b *keepBudget, used, kept []T, size uint64) []T {
	if cap(used) > cap(kept) {
		kept = used
	}
	if !b.keep(uint64(cap(kept)) * size) {
		return nil
	}
	return kept[:0]
}

// ReleaseBatchScratch finishes a whole-input invocation. Saved trace events
// may retain its parser, so detach private references after recycling scratch.
// Node storage is separately allocated and remains owned by returned results.
func (p *Parser) ReleaseBatchScratch() {
	p.Missing, p.MissingLen, p.missingNewest = nil, 0, 0
	p.ReleaseScratch()
	p.ReleaseTraceReferences()
}

// ReleaseTraceReferences detaches a finished traced parser after its owner has
// transferred reusable state. It does not mutate result or event backing arrays.
func (p *Parser) ReleaseTraceReferences() {
	if p.Tr != nil {
		*p = Parser{Aborted: p.Aborted}
	}
}

// grow returns a slice of n elements, reusing buf if it is large enough. The elements are not
// cleared.
func grow[T any](buf []T, n int) []T {
	if cap(buf) >= n {
		return buf[:n]
	}
	return make([]T, n)
}

func NewStreamParser(prog *SharedProgram, r io.Reader, unit input.PositionUnit) *Parser {
	return NewControlledStreamParser(prog, r, unit, nil)
}

func NewControlledStreamParser(prog *SharedProgram, r io.Reader, unit input.PositionUnit, control *BudgetControl) *Parser {
	p := &Parser{Prog: prog, Input: Input{Unit: unit, Control: control, BaseLine: 1, BaseCol: 1, Stream: true}, Memo: NewMemoTable(), MaxDepth: DefaultMaxDepth}
	if BudgetControlsEnabled && control != nil {
		r = &StreamReaderObserver{Reader: r, Result: &p.readerResult, Control: control}
	}
	p.Reader = bufio.NewReader(r)
	if StreamPrefixIsolation {
		p.NodeChunks = -NodeChunk / 8 // Small prefixes use private exact-size storage.
	}
	return p
}

// SetReaderInput makes the input of p the input that r yields, read as the parse demands it
// (Fill) and kept whole, in the unit unit: the input of a reader parse, which reads like a stream
// but takes the texts of nodes and counts its units as a parse of a string does. A positive
// maxInput fails the parse when it demands a unit beyond it (Input.MaxInput).
func (p *Parser) SetReaderInput(r io.Reader, unit input.PositionUnit, control *BudgetControl, maxInput int) {
	p.Input = Input{Unit: unit, Control: control, MaxInput: maxInput, BaseLine: 1, BaseCol: 1, ReaderCommits: true}
	if sc := p.Scratch; sc != nil {
		p.Bs = sc.bytes[:0]
	}
	if BudgetControlsEnabled && control != nil {
		r = &StreamReaderObserver{Reader: r, Result: &p.readerResult, Control: control}
	}
	p.Reader = bufio.NewReader(r)
}

// Loaded returns the position of the end of the input read so far.
func (in *Input) Loaded() int {
	if DocumentPieceInput && in.Pieces != nil {
		return in.Pieces.N
	}
	return in.Base + len(in.Bs)
}

// Fill reads the input up to just before position n and reports whether it succeeded.
// Once the required amount has been read, it reads only what is already buffered and does not
// wait for more.
func (in *Input) Fill(n int) bool {
	if BudgetControlsEnabled && in.Control != nil {
		in.Control.Demand(n)
	}
	ok := in.fill(n)
	if limit, ok := in.inputLimit(); ok && n > limit && in.Loaded() > limit {
		// The outcome does not depend on how the reader chunks the stream: the parser needed
		// the unit at MaxInput and the stream holds it. Loaded is at least n unless the stream ended.
		panic(Fatal{Err: &runtime.LimitError{Kind: runtime.LimitInput, Limit: uint64(in.MaxInput), Requested: uint64(in.unitsAt(min(n, in.Loaded())))}})
	}
	return ok
}

// inputLimit returns the byte offset at which the Input limit (MaxInput, in the position unit) is
// exceeded: MaxInput itself under the byte unit, and the start of character MaxInput under the
// code-point unit, once the stream has read that character. It reports false while no limit applies.
func (in *Input) inputLimit() (int, bool) {
	if in.MaxInput <= 0 {
		return 0, false
	}
	if in.Unit == input.Bytes {
		return in.MaxInput, true
	}
	return in.charLimit, in.charLimitSet
}

// unitsAt returns the position in the position unit of the byte offset off of a stream: off itself
// under the byte unit, and the characters before it under the code-point unit.
func (in *Input) unitsAt(off int) int {
	if in.Unit == input.Bytes {
		return off
	}
	if off >= in.Base+len(in.Bs) {
		return in.BaseChars + utf8.RuneCount(in.Bs)
	}
	return in.BaseChars + utf8.RuneCount(in.Bs[:max(0, off-in.Base)])
}

func (in *Input) fill(n int) bool {
	for in.Loaded() < n && !in.Eof {
		in.read()
		for in.Reader.Buffered() > 0 {
			if in.Unit == input.CodePoints {
				if b, _ := in.Reader.Peek(in.Reader.Buffered()); !utf8.FullRune(b) {
					break
				}
			}
			in.read()
		}
	}
	return in.Loaded() >= n
}

func (in *Input) read() {
	if BudgetControlsEnabled && in.Control != nil {
		in.Control.Check() // reading the input is no event: it counts no unit
	}
	var err error
	var b byte
	var chr [utf8.UTFMax]byte
	var n int
	in.ReaderCall = true
	if in.Unit == input.Bytes {
		b, err = in.Reader.ReadByte()
	} else {
		n, err = in.readRune(&chr)
	}
	in.ReaderCall = false
	if err != nil && err != io.EOF {
		panic(Fatal{err})
	}
	if BudgetControlsEnabled && in.Control != nil {
		returned := in.readerResult
		in.readerResult = nil
		in.Control.checkAfterReader(returned)
	}
	if err == io.EOF {
		in.Eof = true
	} else if in.Unit == input.Bytes {
		in.Bs = append(in.Bs, b)
	} else {
		if in.Unit == input.CodePoints {
			in.loadedChars++
			if in.MaxInput > 0 && in.loadedChars == in.MaxInput+1 {
				in.charLimit, in.charLimitSet = in.Loaded(), true // the start of character MaxInput
			}
		}
		in.Bs = append(in.Bs, chr[:n]...)
	}
}

// readRune decodes the next character of the reader. It reads more of the reader only while the
// bytes that it holds are not a whole character, as ReadRune does, but a reader that fails before
// they are complete ends the parse with its error, where ReadRune would decode them as invalid
// UTF-8 and defer the error: those bytes may start a character that the failure cut, and deciding
// it needs the input after them (spec/runtime/parsing.md#reader-input). At the end of the input the
// bytes are decided, and decode as they are. It makes the reader calls that ReadRune makes, and no
// more after the end.
func (in *Input) readRune(chr *[utf8.UTFMax]byte) (int, error) {
	b, _ := in.Reader.Peek(min(in.Reader.Buffered(), utf8.UTFMax)) // no read: within the buffer
	for !in.readerEnded && !utf8.FullRune(b) {
		more, err := in.Reader.Peek(len(b) + 1)
		if err == io.EOF {
			in.readerEnded = true
		} else if err != nil {
			return 0, err
		}
		b = more
	}
	if len(b) == 0 {
		return 0, io.EOF
	}
	_, size := utf8.DecodeRune(b)
	// The bytes of the character are kept as read: an invalid byte is one character of its own.
	n := copy(chr[:], b[:size])
	_, _ = in.Reader.Discard(size)
	return n, nil
}

// Decode returns the character at position i, its size (in units), and the end of the examined
// range.
func (in *Input) Decode(i int) (r rune, size, examined int, ok bool) {
	if i < in.Floor {
		if in.anchored != nil {
			return in.decodeBelow(i)
		}
		return 0, 0, i + 1, false
	}
	if DocumentPieceInput && in.Pieces != nil {
		return in.decodePieces(i)
	}
	if !in.Fill(i + 1) {
		return 0, 0, i + 1, false
	}
	b := in.Bs[i-in.Base:]
	if b[0] < utf8.RuneSelf {
		return rune(b[0]), 1, i + 1, true
	}
	// A complete rune (including an invalid prefix) needs no future bytes.
	// Wait only while the available UTF-8 prefix is genuinely incomplete.
	for !in.Eof && !utf8.FullRune(b) {
		in.fill(in.Loaded() + 1)
		b = in.Bs[i-in.Base:]
	}
	r, size = utf8.DecodeRune(b)
	if r == utf8.RuneError && size == 1 {
		return r, size, i + invalidLen(b), true
	}
	return r, size, i + size, true
}

// invalidLen returns how many bytes decoding the invalid UTF-8 at the start of b examined: the
// bytes up to the first that makes it invalid, or one more than len(b) when b ends inside a valid
// prefix, since the end of the input decided the decoding and an insertion there may complete the
// character.
func invalidLen(b []byte) int {
	k := 1
	for k <= len(b) && !utf8.FullRune(b[:k]) {
		k++
	}
	return k
}

// byteAt returns the byte at position i when the unit is Bytes.
func (in *Input) byteAt(i int) (byte, bool) {
	if i < in.Floor {
		if in.anchored != nil {
			return byte(in.unitBelow(i)), true
		}
		return 0, false
	}
	if !in.Fill(i + 1) {
		return 0, false
	}
	if DocumentPieceInput && in.Pieces != nil {
		b, _ := in.Pieces.At(i)
		return byte(b), true
	}
	return in.Bs[i-in.Base], true
}

func (in *Input) Text(start, end int) string {
	// A stream cuts the text at its last commit point, below which input may be discarded (possibly
	// leaving nothing). Only a trace reads there: no text of a node begins before it (RangeText).
	start, end = max(start, in.TextFloor), max(end, in.TextFloor)
	if start < in.Floor && in.anchored != nil {
		return in.textBelow(start, end)
	}
	if DocumentPieceInput && in.Pieces != nil {
		if BudgetControlsEnabled && in.Control != nil {
			return normalizedString(in.controlledPieceText(start, end), in.Unit)
		}
		return normalizedString(in.Pieces.Text(start, end), in.Unit)
	}
	if !in.SrcOK && in.Unit != input.Bytes && in.Eof && in.Reader == nil && in.Base == 0 {
		if !in.decoded {
			in.decodeSource()
		}
		if in.decOffs != nil {
			return in.dec[in.decOffs[start]:in.decOffs[end]]
		}
		if in.decWide != nil {
			return in.dec[in.decWide[start]:in.decWide[end]]
		}
	}
	if in.SrcOK {
		return in.Src[start:end]
	}
	if StreamTextSnapshots && in.Reader != nil {
		return in.snapshotText(start, end)
	}
	if BudgetControlsEnabled && in.Control != nil {
		return in.detachedText(start-in.Base, end-in.Base)
	}
	return normalizedText(in.Bs[start-in.Base:end-in.Base], in.Unit)
}

// normalizedText is the text of the window bytes b: in Bytes they are the text, and in CodePoints
// each byte of invalid UTF-8 reads as U+FFFD, as the code-point unit reads it.
func normalizedText(b []byte, unit input.PositionUnit) string {
	return normalizedString(string(b), unit)
}

// normalizedString is normalizedText of the string s.
func normalizedString(s string, unit input.PositionUnit) string {
	if unit == input.Bytes || utf8.ValidString(s) {
		return s
	}
	out := make([]byte, 0, len(s)+8)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		out = utf8.AppendRune(out, r)
		i += size
	}
	return string(out)
}

// decodeSource decodes a whole code-point input containing invalid UTF-8 and builds the table of
// the result by byte offset, so that text slices it like a valid source. It runs once, on the first
// text, and costs the length of the input; a recognition that takes no text never pays it.
func (in *Input) decodeSource() {
	raw := in.dec
	if raw == "" {
		raw = string(in.Bs)
	}
	if len(raw) > offsLimit {
		var out strings.Builder
		offs := make([]int, len(raw)+1)
		for i := 0; i < len(raw); {
			offs[i] = out.Len()
			r, size := utf8.DecodeRuneInString(raw[i:])
			out.WriteRune(r)
			i += size
		}
		offs[len(raw)] = out.Len()
		in.dec, in.decWide, in.decoded = out.String(), offs, true
		return
	}
	var out strings.Builder
	offs := make([]int32, len(raw)+1)
	for i := 0; i < len(raw); {
		offs[i] = int32(out.Len())
		r, size := utf8.DecodeRuneInString(raw[i:])
		out.WriteRune(r)
		i += size
	}
	offs[len(raw)] = int32(out.Len())
	// An interrupted decoding leaves the input untouched, so the next text retries it.
	in.dec, in.decOffs, in.decoded = out.String(), offs, true
}

// isNewline reports whether position i holds a newline character (used to detect line starts).
func (in *Input) isNewline(i int) bool {
	if DocumentPieceInput && in.Pieces != nil {
		b, ok := in.Pieces.At(i)
		return ok && b == '\n'
	}
	// A newline is the byte '\n', which no other character contains.
	b, ok := in.byteAt(i)
	return ok && b == '\n'
}

// lineCol returns the line and column (in Unit) of position pos.
func (in *Input) lineCol(pos int) (int, int) {
	if pos < in.Floor && in.anchored != nil {
		return in.lineColBelow(pos)
	}
	if in.Eof && in.Base == 0 && in.anchored == nil {
		// The whole input is loaded: look the line up in a table of line starts, built on first
		// use, instead of scanning from the start for each error. A reader parse, whose watermark
		// drops input, scans as a stream does.
		if in.Lines == nil {
			in.buildLines()
		}
		pos = min(pos, in.Loaded())
		i, _ := slices.BinarySearch(in.Lines, pos+1)
		return i, in.colBetween(in.Lines[i-1], pos) + 1
	}
	// A stream buffer: scan each unit once, whatever the order of the queries, and look the
	// position up in the line starts found so far.
	pos = max(min(pos, in.Loaded()), in.Base)
	if in.streamLines == nil {
		in.streamLines = &streamLines{}
	}
	sl := in.streamLines
	sl.scanned = max(sl.scanned, in.Base)
	for ; sl.scanned < pos; sl.scanned++ {
		if in.Bs[sl.scanned-in.Base] == '\n' {
			sl.starts = append(sl.starts, sl.scanned+1)
		}
	}
	if in.keepLines {
		return in.lineColOf(sl.starts, pos)
	}
	// k is the number of line starts at or before pos.
	k, _ := slices.BinarySearch(sl.starts, pos+1)
	if k == 0 {
		return in.BaseLine, in.BaseCol + in.colBetween(in.Base, pos)
	}
	return in.BaseLine + k, in.colBetween(sl.starts[k-1], pos) + 1
}

// colBetween is the number of units from the line start from to the position to, in the position
// unit: the bytes in Bytes, and the characters, each invalid byte one, in CodePoints.
func (in *Input) colBetween(from, to int) int {
	if in.Unit == input.Bytes {
		return to - from
	}
	if in.Bs == nil {
		// A text input keeps its source and no buffer: count the characters of its text. The count
		// of normalized text equals the count of the invalid-byte-as-one-character source.
		return utf8.RuneCountInString(in.Text(from, to))
	}
	return utf8.RuneCount(in.Bs[from-in.Base : to-in.Base])
}

// lineColOf is the line and column of pos from the positions of all the line starts before it.
func (in *Input) lineColOf(starts []int, pos int) (int, int) {
	k, _ := slices.BinarySearch(starts, pos+1)
	if k == 0 {
		if in.Unit == input.Bytes {
			return 1, pos + 1
		}
		return 1, in.colBetween(in.Base, pos) + 1
	}
	return 1 + k, in.colBetween(starts[k-1], pos) + 1
}

// tracedLineCol is the line and column of pos that the trace source of an observed reader parse
// answers: below the floor, from the line starts that the parse keeps (keepLines), without the floor
// that the parse's own conversions go through.
func (in *Input) tracedLineCol(pos int) (int, int) {
	if pos >= in.Floor {
		return in.lineCol(pos)
	}
	in.lineCol(in.Floor) // the line starts below the floor are scanned
	return in.lineColOf(in.streamLines.starts, pos)
}

// buildLines builds the table of the positions where lines start.
func (in *Input) buildLines() {
	// A Document retains successful lookup tables across invocations. An
	// interrupted scan must leave no partial table for a later parse to reuse.
	complete := false
	defer func() {
		if !complete {
			in.Lines = nil
		}
	}()
	in.Lines = append(in.Lines[:0], 0)
	if DocumentPieceInput && in.Pieces != nil {
		for _, p := range in.Pieces.Parts {
			for i := 0; i < len(p.Text); i++ {
				if p.Text[i] == '\n' {
					in.Lines = append(in.Lines, p.start+i+1)
				}
			}
		}
		complete = true
		return
	}
	for i := range in.Bs {
		if in.Bs[i] == '\n' {
			in.Lines = append(in.Lines, i+1)
		}
	}
	complete = true
}

// Discard discards the input before position keep. The buffer holds read-ahead input, so it is
// compacted in place only once at least half of it can go: copying the rest on every call would
// cost the size of the buffer per element of a stream.
func (in *Input) Discard(keep int) {
	in.dropPrefix(keep, false)
	if in.Unit == input.CodePoints {
		// The index keeps the block of the floor: the blocks below it go with the discarded input.
		in.index.FreeBelow(in.Floor)
	}
}

// dropPrefix is Discard, and with poison it overwrites the discarded bytes with PoisonUnit before
// they go (a mutant that makes a read of a dropped byte visible). It counts the characters first, so
// the count sees the bytes that were there.
func (in *Input) dropPrefix(keep int, poison bool) {
	keep = in.charStart(keep)
	n := keep - in.Base
	if n <= 0 || 2*n < len(in.Bs) {
		return
	}
	in.BaseLine, in.BaseCol = in.lineCol(keep)
	if in.Unit == input.CodePoints {
		in.indexTo(keep)
		in.BaseChars += utf8.RuneCount(in.Bs[:n])
	}
	if poison {
		for i := range in.Bs[:n] {
			in.Bs[i] = PoisonUnit
		}
	}
	// Drop the line starts up to the new base; lineCol has scanned up to keep (or the end).
	if sl := in.streamLines; sl != nil && !in.keepLines {
		k, _ := slices.BinarySearch(sl.starts, keep+1)
		sl.starts = sl.starts[:copy(sl.starts, sl.starts[k:])]
	}
	in.Bs = in.Bs[:CopyStreamPrefix(in.Bs, in.Bs[n:])]
	in.Base = keep
	in.Floor = max(in.Floor, keep)
	if StreamTextSnapshots && in.StreamText.End <= keep {
		in.StreamText.Source = ""
	}
}

// charStart returns the start of the character that holds the byte offset off: off itself in Bytes,
// and in CodePoints the offset, within the three bytes before it, of the byte that begins the
// character (a discard keeps whole characters; the window's first byte is always a character start).
func (in *Input) charStart(off int) int {
	if in.Unit == input.Bytes {
		return off
	}
	for i := 0; i < utf8.UTFMax-1 && off > in.Base && off-in.Base < len(in.Bs) && !utf8.RuneStart(in.Bs[off-in.Base]); i++ {
		off--
	}
	return off
}

// Peek returns the character at the current position and its size.
func (p *Parser) Peek() (rune, int, bool) {
	r, size, examined, ok := p.Decode(p.Pos)
	p.touch(examined)
	return r, size, ok
}

// MatchLiteral advances past the string lit if it matches at the current position, and counts the
// input it advanced over (countUnits): its bytes in Bytes, and its characters in CodePoints. A
// literal that does not match counts nothing.
func (p *Parser) MatchLiteral(rs []rune, bs []byte) bool {
	start := p.Pos
	if !p.advanceLiteral(rs, bs) {
		return false
	}
	if p.Unit == input.Bytes {
		p.countUnits(p.Pos - start)
	} else {
		p.countUnits(len(rs))
	}
	return true
}

// advanceLiteral is MatchLiteral without the count. The literal is compared with its UTF-8 bytes bs;
// in CodePoints a literal that is not a prefix of the input leaves the position at the last character
// boundary of the matched bytes, and examines the character that differs.
func (p *Parser) advanceLiteral(rs []rune, bs []byte) bool {
	if DocumentPieceInput && p.Pieces != nil {
		return p.matchLiteralPieces(rs, bs)
	}
	if loadedLiterals && p.Eof && p.Pos >= p.Floor {
		// The whole input is loaded: compare in one go.
		in := p.Bs[p.Pos-p.Base:]
		k := 0
		for k < len(bs) && k < len(in) && in[k] == bs[k] {
			k++
		}
		if k == len(bs) {
			p.touch(p.Pos + k)
			p.Pos += k
			return true
		}
		if p.LiteralHasReplacement(rs) {
			return p.matchLiteralRunes(rs)
		}
		return p.mismatch(in, k)
	}
	if p.Unit == input.Bytes {
		start := p.Pos
		for _, b := range bs {
			p.touch(p.Pos + 1)
			c, ok := p.byteAt(p.Pos)
			if !ok || c != b {
				if p.LiteralHasReplacement(rs) {
					p.Pos = start
					return p.matchLiteralRunes(rs)
				}
				return false
			}
			p.Pos++
		}
		return true
	}
	for _, r := range rs {
		p.touch(p.Pos + 1)
		c, size, examined, ok := p.Decode(p.Pos)
		p.touch(examined)
		if !ok || c != r {
			return false
		}
		p.Pos += size
	}
	return true
}

// mismatch ends a literal of the loaded input in that k bytes of it matched. In Bytes the position is
// after the k bytes; in CodePoints it is at the last character boundary of them, and the character
// there is examined whole. It returns false.
func (p *Parser) mismatch(in []byte, k int) bool {
	if p.Unit == input.Bytes {
		p.touch(p.Pos + k + 1)
		p.Pos += k
		return false
	}
	// The character at the mismatch: the one that holds byte k, or, when the input ends at k, the last
	// one, which is whole if it ends there (the literal matched it).
	b := min(k, len(in)-1)
	for b > 0 && !utf8.RuneStart(in[b]) {
		b--
	}
	size, examined := 1, 1
	if b >= 0 && b < len(in) {
		var r rune
		r, size = utf8.DecodeRune(in[b:])
		examined = size
		// An invalid character is examined as Decode examines it: up to the byte that makes it invalid.
		if r == utf8.RuneError && size == 1 {
			examined = invalidLen(in[b:])
		}
	}
	if k == len(in) && b+size == len(in) {
		b += size
		size = 1
		examined = size
	}
	p.touch(p.Pos + b + examined)
	p.Pos += max(b, 0)
	return false
}

// MatchLiteralFold advances past a case-insensitive literal if the input matches it. rs are the
// folded runes of the literal (foldedRunes). It compares them one at a time as MatchChar does, so
// that only ASCII letters ignore case and a mismatch examines what the plain literal's would. A
// literal that matches counts the input it advanced over (countUnits).
func (p *Parser) MatchLiteralFold(rs []rune) bool {
	start := p.Pos
	for _, want := range rs {
		size, ok := p.MatchChar(want, true)
		if !ok {
			return false
		}
		p.Pos += size
	}
	if p.Unit == input.Bytes {
		p.countUnits(p.Pos - start)
	} else {
		p.countUnits(len(rs))
	}
	return true
}

// LiteralHasReplacement reports whether the literal holds the replacement character, which a byte
// mismatch must then retry by decoding. It scans the literal, a constant of the grammar.
func (p *Parser) LiteralHasReplacement(rs []rune) bool {
	return slices.Contains(rs, utf8.RuneError)
}

// LiteralText preserves matched input bytes when replacement decoding accepts
// a shorter spelling than the literal's valid UTF-8 encoding.
func (p *Parser) LiteralText(start int, text string) string {
	if p.Unit == input.Bytes && p.Pos-start != len(text) {
		return p.Text(start, p.Pos)
	}
	return text
}

// matchLiteralRunes handles replacement characters that can occupy one invalid
// input byte or three valid UTF-8 bytes. It compares the characters one at a time as MatchChar
// does: only U+FFFD decodes, and the others examine their bytes up to the first that differs.
func (p *Parser) matchLiteralRunes(rs []rune) bool {
	for _, want := range rs {
		size, ok := p.MatchChar(want, false)
		if !ok {
			return false
		}
		p.Pos += size
	}
	return true
}

func (p *Parser) AtEOF() bool {
	p.touch(p.Pos + 1)
	return !p.Fill(p.Pos + 1)
}

// AtLineStart reports whether the current position is at the start of a line. It examines the
// preceding character, or the absence of one: in both cases the result depends on the input
// before the position, so it records that (lw), which keeps a Document from shifting the result
// past an edit before it.
func (p *Parser) AtLineStart() bool {
	p.lw = Min2(p.lw, p.Pos-1)
	if p.Pos == 0 {
		return true
	}
	return p.isNewline(p.Pos - 1)
}

// AtInputStart reports whether the current position is the start of the input. Like
// AtLineStart, the result depends on the input before the position.
func (p *Parser) AtInputStart() bool {
	p.lw = Min2(p.lw, p.Pos-1)
	return p.Pos == 0
}

// TextLen returns the length of the string in unit u.
func TextLen(u input.PositionUnit, s string) int {
	if u == input.Bytes {
		return len(s)
	}
	return utf8.RuneCountInString(s)
}

// ValidBoundary checks, when the unit is Bytes, that the position lies on a character boundary.
func ValidBoundary(text string, unit input.PositionUnit, pos int) error {
	if unit == input.Bytes && pos < len(text) && !utf8.RuneStart(text[pos]) {
		// A continuation byte is interior only when a valid rune covers
		// it. Invalid bytes are separate one-byte replacement characters.
		// No UTF-8 character starts more than three bytes before pos.
		for start := pos - 1; start >= max(0, pos-utf8.UTFMax+1); start-- {
			if utf8.RuneStart(text[start]) {
				_, size := utf8.DecodeRuneInString(text[start:])
				if start+size > pos {
					return fmt.Errorf("position %d is not at a character boundary", pos)
				}
				break
			}
		}
	}
	return nil
}

// Backend is the backend used to run a parse.
type Backend int

const (
	// Default is the default backend. It uses the closure engine if the grammar's AST is available,
	// and bytecode otherwise.
	Default Backend = iota
	// Closure assembles parsing expressions into Go functions and runs them (the closure engine).
	Closure
	// Bytecode runs bytecode on the VM. Rule calls use host (Go) recursion (the recursive model).
	Bytecode
	// BytecodeIterative runs bytecode on the VM. Rule calls and Operators Rule expressions also run on the VM
	// stack, so deeply nested input does not consume the host stack (the iterative model).
	BytecodeIterative
)

func (b Backend) String() string {
	switch b {
	case Bytecode:
		return "bytecode"
	case BytecodeIterative:
		return "bytecode-iterative"
	case Closure:
		return "closure"
	}
	return "default"
}

// FoldASCIIRune folds an ASCII upper-case letter to lower case and returns any other rune as it is:
// the folding of the literals that match regardless of ASCII case.
func FoldASCIIRune(r rune) rune {
	if 'A' <= r && r <= 'Z' {
		return r + ('a' - 'A')
	}
	return r
}
