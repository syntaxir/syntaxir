package libgo

import (
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Deep nesting (design record 094). Calls of the rules of a cycle and levels of an Operators Rule
// nest on the goroutine stack while the nesting (Parser.Depth) is at most a threshold, and past it
// run in their resumable form: a frame on a stack that the parser owns, stepped by a driver loop, so
// that the goroutine stack of a parse is bounded by a constant of the grammar whatever the input.
//
// A resumable function is printed from the same Exec IR as its plain form (print.ResumableFunc). Its
// frame holds the point where it suspended and the locals live across that point; a suspension
// pushes the frame of the callee and returns to the driver, which steps the top frame until it ends
// and then resumes the frame below it with the callee's results, which the callee left in the
// parser. A driver runs from the frame it is started with until that frame ends, so its caller sees
// an ordinary call.
//
// Frames come from chunked stacks, one for each frame type, whose chunks never move, so that a frame
// keeps its address while it is live; a frame given back is cleared, so that the stack keeps no value
// of an earlier frame alive.
//
// The memory limit counts the call stack by the deepest nesting of the parse times the bytes of a
// level of the grammar (grammar.levelBytes), whether the levels ran on the goroutine stack or on the
// frame stacks: what a parse counts does not depend on the threshold. The frame stacks and the
// drivers' stacks hold that call stack, so their chunks are not counted besides.

// frameEntryBytes is the size of an entry of a driver's stack.
const frameEntryBytes = unsafe.Sizeof(Frame[*Parser](nil))

// LevelBytes is for generated parsers; not a stable API. It returns the bytes of a level of the call
// stack of a grammar whose levels hold at most calls calls (common.LevelCalls) and whose package has
// resumable functions with frames of the sizes frames (DeepFrameBytes): each call counts the frames
// that it may take from the library's stacks (deepCallBytes) and the largest frame of the package,
// with its two entries of a driver's stack.
func LevelBytes(calls int, frames ...uintptr) uint64 {
	var most uintptr
	for _, f := range frames {
		most = max(most, f)
	}
	if most > 0 {
		most += 2 * frameEntryBytes
	}
	return uint64(calls) * uint64(deepCallBytes+most)
}

// DeepFrameBytes is for generated parsers; not a stable API. It returns the size of a frame of type
// T, which a resumable function of the package takes (LevelBytes).
func DeepFrameBytes[T any]() uintptr { return unsafe.Sizeof(*new(T)) }

// deepState is the state of the resumable forms of a parse.
type deepState struct {
	driver deepDriver[*Parser]
	// tdriver is the driver of the typed library's frames, which a typed parse runs on its TParser.
	tdriver deepDriver[*TParser]
	// at is the nesting past which calls run in their resumable form: deepFrom, or what a test sets.
	at     int
	stacks deepStacks
	ret    deepResults
	// gen holds the frame stacks of the resumable functions of the generated package that owner names,
	// by the index that the package gives each frame type (DeepTake). A pooled parser serves every
	// generated package that imports the library, whose indexes name other frame types.
	gen   []genStack
	owner *DeepOwner
}

// DeepOwner is for generated parsers; not a stable API. A generated package with resumable functions
// declares a variable of this type, whose address names the frame stacks of the package (DeepTake). It
// has a size, so that two such variables never share an address.
type DeepOwner struct{ _ byte }

// genStack is a frame stack of a generated parser's frame type.
type genStack interface {
	begin()
	keep(b *keepBudget)
}

// begin starts a parse: the threshold is deepFrom, and no frame stack holds a frame.
func (s *deepState) begin() {
	s.at = deepFrom
	s.stacks.begin()
	for _, g := range s.gen {
		if g != nil {
			g.begin()
		}
	}
}

// keep returns the state that the next parse of a pooled parser starts with: the driver's stack and the
// leading chunks of the frame stacks that fit the budget b. Every frame was given back cleared, also by
// a parse that ended in a panic, whose drivers unwound their frames.
func (s *deepState) keep(b *keepBudget) deepState {
	k := deepState{driver: deepDriver[*Parser]{frames: keepStack(b, s.driver.frames, uint64(unsafe.Sizeof(Frame[*Parser](nil))))}, stacks: s.stacks}
	k.tdriver.frames = keepStack(b, s.tdriver.frames, uint64(unsafe.Sizeof(Frame[*TParser](nil))))
	k.stacks.keep(b)
	if b.keep(uint64(cap(s.gen)) * uint64(unsafe.Sizeof(genStack(nil)))) {
		k.gen, k.owner = s.gen, s.owner
		for _, g := range k.gen {
			if g != nil {
				g.keep(b)
			}
		}
	}
	return k
}

// DeepTake is for generated parsers; not a stable API. It takes a cleared frame of type T from the
// frame stack of index i of the generated package that o names, in the parser p. The stacks of
// another package, which an earlier parse of the pooled parser left, are dropped first.
func DeepTake[T any](p *Parser, o *DeepOwner, i int) *T {
	if p.deep.owner != o {
		clear(p.deep.gen)
		p.deep.gen, p.deep.owner = p.deep.gen[:0], o
	}
	for len(p.deep.gen) <= i {
		p.deep.gen = append(p.deep.gen, nil)
	}
	if p.deep.gen[i] == nil {
		p.deep.gen[i] = &frameStack[T]{}
	}
	// A generated parser gives each frame type an index of its own.
	return p.deep.gen[i].(*frameStack[T]).take()
}

// DeepGive is for generated parsers; not a stable API. It gives back the frame at the top of the frame
// stack of index i of the parser p, whose frames have type T.
func DeepGive[T any](p *Parser, i int) { p.deep.gen[i].(*frameStack[T]).give() }

// DeepPush is for generated parsers; not a stable API. It pushes the frame f, which a resumable
// function took for a call it suspends at, on the driver's stack.
func (p *Parser) DeepPush(f Frame[*Parser]) { p.deep.driver.push(f) }

// DeepCall is for generated parsers; not a stable API. It pushes the resumable form of the call of
// rule r at binding level min (Call), whose results the frame reads from DeepV and DeepOK.
func (p *Parser) DeepCall(r *Rule, min int) { p.deep.driver.push(p.deepTakeCall(r, min)) }

// DeepInvokePlain is for generated parsers; not a stable API. It pushes the resumable form of the
// unmemoized call of rule r, which has no captures, at binding level min (InvokePlain).
func (p *Parser) DeepInvokePlain(r *Rule, min int) {
	p.callUnit(r.Rec)
	if usedFeatures&featureObserve != 0 && p.Observation != nil {
		p.deep.driver.push(p.deepTakeInvokePlainObserved(r, min))
		return
	}
	p.deep.driver.push(p.deepTakeInvokePlainBody(r, min))
}

// DeepPast is for generated parsers; not a stable API. It reports whether the nesting is past the
// threshold, where a plain call of a rule with a resumable form leaves its direct call of the body for
// InvokePlain, which runs that form on the frame stack.
func (p *Parser) DeepPast() bool { return p.Depth > p.deep.at }

// DeepOperatorsRuleParse is for generated parsers; not a stable API. It takes a frame of the resumable
// form of OperatorsRuleParse of the rule r, which has an Operators Rule, at binding level min: the
// resumable form of the body of r (Rule.Deep).
func (p *Parser) DeepOperatorsRuleParse(r *Rule, min int) Frame[*Parser] {
	return p.deepTakeOperatorsRuleParse(r, min)
}

// deepBody is the operation rule.body in a resumable form: it counts the evaluation as body does, and
// pushes the resumable form of the body of r, or, for a body without one, runs it and leaves its
// results for the frame, which then resumes at once.
func (p *Parser) deepBody(r *Rule, min int) {
	if p.Document != nil || p.Observation != nil {
		p.evaluating()
	}
	if r.Deep != nil {
		p.deep.driver.push(r.Deep(p, min))
		return
	}
	p.DeepV, p.DeepOK = r.Body(p, min)
}

// deepMatch is the operation opr.match in a resumable form, for the line l.
func (p *Parser) deepMatch(l *OperatorsRuleLine) {
	if l.MDeep != nil {
		p.deep.driver.push(l.MDeep(p))
		return
	}
	p.DeepV, p.DeepOK = l.M(p)
}

// deepSkip is the operation opr.skip in a resumable form, for the Operators Rule of rule r: its
// result, whether the skip matched, is DeepOK.
func (p *Parser) deepSkip(r *Rule) {
	if o := r.OperatorsRule; o.SkipDeep != nil {
		p.deep.driver.push(o.SkipDeep(p))
		return
	}
	_, p.DeepOK = r.OperatorsRule.Skip(p)
}

// operatorsRuleLevelAt runs a level of the activation of the Operators Rule of r at binding level min:
// past the threshold in its resumable form, on the frame stack.
func (p *Parser) operatorsRuleLevelAt(r *Rule, min int) (*valueimpl.Node, bool) {
	if p.Depth > p.deep.at {
		return p.DeepOperatorsRuleLevel(r, min)
	}
	return p.operatorsRuleLevel(r, min)
}

// DeepOperatorsRuleLevel is for generated parsers; not a stable API. It runs a level of the activation
// of the Operators Rule of r at binding level min in its resumable form, on the frame stack, as
// operatorsRuleLevelAt does past the threshold (DeepPast). The printed functions of an Operators Rule
// call it at the entry of a level past the threshold, so that the level and every level it nests run
// on the frame stack.
func (p *Parser) DeepOperatorsRuleLevel(r *Rule, min int) (*valueimpl.Node, bool) {
	p.deep.driver.drive(p, p.deepTakeOperatorsRuleLevel(r, min))
	return p.DeepV, p.DeepOK
}

// DeepPush is Parser.DeepPush for the typed library.
func (p *TParser) DeepPush(f Frame[*TParser]) { p.deep.tdriver.push(f) }

// DeepCall is Parser.DeepCall for the typed library (Call), whose results the frame reads from DeepTV and
// DeepOK.
func (p *TParser) DeepCall(r *TRule, min int) {
	if usedFeatures&featureObserve != 0 && p.Observation != nil {
		p.deep.tdriver.push(p.deepTakeCallObserved(r, min))
		return
	}
	p.deep.tdriver.push(p.deepTakeCallBody(r, min))
}

// DeepInvokePlain is Parser.DeepInvokePlain for the typed library (InvokePlain).
func (p *TParser) DeepInvokePlain(r *TRule, min int) {
	p.callUnit(r.Rec)
	if usedFeatures&featureObserve != 0 && p.Observation != nil {
		p.deep.tdriver.push(p.deepTakeInvokePlainObserved(r, min))
		return
	}
	p.deep.tdriver.push(p.deepTakeInvokePlainBody(r, min))
}

// DeepOperatorsRuleParse is Parser.DeepOperatorsRuleParse for the typed library.
func (p *TParser) DeepOperatorsRuleParse(r *TRule, min int) Frame[*TParser] {
	return p.deepTakeOperatorsRuleParse(r, min)
}

// bodyOf is Parser.bodyOf for the typed library.
func (p *TParser) bodyOf(r *TRule) func(*TParser, int) (any, bool) {
	if p.track || p.Depth > p.deep.at {
		p.bodyRule = r
		return (*TParser).bodyPending
	}
	return r.Body
}

// bodyPending is Parser.bodyPending for the typed library.
func (p *TParser) bodyPending(min int) (any, bool) {
	r := p.bodyRule
	p.bodyRule = nil
	return p.bodyTracked(r, min)
}

// bodyTracked is Parser.bodyTracked for the typed library.
func (p *TParser) bodyTracked(r *TRule, min int) (any, bool) {
	if p.track {
		p.tevaluating()
	}
	if p.Depth > p.deep.at && r.Deep != nil {
		p.deep.tdriver.drive(p, r.Deep(p, min))
		return p.DeepTV, p.DeepOK
	}
	return r.Body(p, min)
}

// tevaluating counts an evaluation of a rule body for the typed Document's statistics and the
// observation.
func (p *TParser) tevaluating() {
	if p.TypedDocument != nil {
		p.Document.stats.Evaluated++
	}
	p.Observation.Evaluated()
}

// deepBody is Parser.deepBody for the typed library.
func (p *TParser) deepBody(r *TRule, min int) {
	p.tevaluating()
	if r.Deep != nil {
		p.deep.tdriver.push(r.Deep(p, min))
		return
	}
	p.DeepTV, p.DeepOK = r.Body(p, min)
}

// deepMatch is Parser.deepMatch for the typed library.
func (p *TParser) deepMatch(l *TOperatorsRuleLine) {
	if l.MDeep != nil {
		p.deep.tdriver.push(l.MDeep(p))
		return
	}
	p.DeepTV, p.DeepOK = l.M(p)
}

// deepSkip is Parser.deepSkip for the typed library.
func (p *TParser) deepSkip(r *TRule) {
	if o := r.OperatorsRule; o.SkipDeep != nil {
		p.deep.tdriver.push(o.SkipDeep(p))
		return
	}
	_, p.DeepOK = r.OperatorsRule.Skip(p)
}

// operatorsRuleLevelAt is Parser.operatorsRuleLevelAt for the typed library.
func (p *TParser) operatorsRuleLevelAt(r *TRule, min int) (any, bool) {
	if p.Depth > p.deep.at {
		return p.DeepOperatorsRuleLevel(r, min)
	}
	return p.operatorsRuleLevel(r, min)
}

// DeepOperatorsRuleLevel is Parser.DeepOperatorsRuleLevel for the typed library.
func (p *TParser) DeepOperatorsRuleLevel(r *TRule, min int) (any, bool) {
	p.deep.tdriver.drive(p, p.deepTakeOperatorsRuleLevel(r, min))
	return p.DeepTV, p.DeepOK
}

// Frame is for generated parsers; not a stable API. It is a frame of the resumable form of a
// function, for the parser type P.
type Frame[P any] interface {
	// Step runs the function from its entry or from the point where it suspended, and reports
	// whether it returned rather than suspended.
	Step(p P) bool
	// Release gives the frame back to its stack.
	Release(p P)
}

// cleaner is a frame whose function protects its body: Cleanup runs the cleanup when the frame's
// body started and did not end, as a deferred call of the plain form would on a panic.
type cleaner[P any] interface {
	Cleanup(p P)
}

// deepDriver is the stack of frames of the resumable forms of a parse.
type deepDriver[P any] struct {
	frames []Frame[P]
}

// push pushes the frame f, which its function's resumable form has taken from its stack.
func (d *deepDriver[P]) push(f Frame[P]) { d.frames = append(d.frames, f) }

// drive runs the frame f and the frames it pushes until f ends. If a panic leaves frames above the
// height of the stack where it started, it runs their pending cleanups from the top down, gives them
// back and lets the panic go on: it does not recover, so the panic keeps its value for the drivers
// below and for the parse entry. It never touches the frames below where it started.
func (d *deepDriver[P]) drive(p P, f Frame[P]) {
	base := len(d.frames)
	d.push(f)
	done := false
	defer func() {
		if !done {
			d.unwind(p, base)
		}
	}()
	for len(d.frames) > base {
		top := d.frames[len(d.frames)-1]
		if top.Step(p) {
			d.frames[len(d.frames)-1] = nil
			d.frames = d.frames[:len(d.frames)-1]
			top.Release(p)
		}
	}
	done = true
}

// unwind runs the pending cleanups of the frames above base from the top down and gives them back.
func (d *deepDriver[P]) unwind(p P, base int) {
	for i := len(d.frames) - 1; i >= base; i-- {
		f := d.frames[i]
		if c, ok := f.(cleaner[P]); ok {
			c.Cleanup(p)
		}
		d.frames[i] = nil
		d.frames = d.frames[:i]
		f.Release(p)
	}
}

// deepChunk is the number of frames in a chunk of a frame stack.
const deepChunk = 32

// frameStack is the stack of the frames of one type. Frames are taken and given back in stack order.
type frameStack[T any] struct {
	chunks [][]T
	n      int // frames taken
}

// take returns a cleared frame from the top of the stack.
func (s *frameStack[T]) take() *T {
	c, i := s.n/deepChunk, s.n%deepChunk
	if c == len(s.chunks) {
		s.chunks = append(s.chunks, make([]T, deepChunk))
	}
	s.n++
	return &s.chunks[c][i]
}

// give gives back the frame at the top of the stack and clears it.
func (s *frameStack[T]) give() {
	s.n--
	var zero T
	s.chunks[s.n/deepChunk][s.n%deepChunk] = zero
}

// keep keeps the leading chunks of the stack that fit the budget b for the next parse, and drops the
// others. Every frame was given back cleared.
func (s *frameStack[T]) keep(b *keepBudget) {
	k := b.chunks(len(s.chunks), deepChunk*uint64(unsafe.Sizeof(*new(T))))
	clear(s.chunks[k:])
	s.chunks = s.chunks[:k]
	s.n = 0
}

// begin starts a parse on the stack: it holds no frame. A parse that ended by a panic gave its frames
// back while it unwound.
func (s *frameStack[T]) begin() { s.n = 0 }

// growEndRef is growEnd for a resumable form, which declares the result by its type, a pointer.
func (p *Parser) growEndRef(g *growState) *ctxResult {
	r := p.growEnd(g)
	return &r
}
