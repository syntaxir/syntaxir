package libgo

import (
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The checkpoints of a start rule with a #stream repetition (spec/runtime/streaming.md#recovery-in-a-stream).
// A parse with recovery enabled whose start rule has a streaming repetition rho keeps, in its strict
// pass, a checkpoint of the state of the start rule's top call at the last commit point: the end of
// the last element of rho that matched. When the strict pass fails with a syntax error after such a
// commit, the recovery pass resumes the top call from the checkpoint instead of starting at the
// beginning of the input, in a stream parse, where the input before the commit point is gone, and in
// every batch parse of the rule alike, so that a stream delivers the elements of the batch parse.
//
// The top call of a pass runs the stream body of the rule (Rule.top, TRule.top), the body that delivers
// the elements in a stream and that records and replays the checkpoint; a batch parse delivers nothing,
// and the body gathers the elements as the rule's own body does. The stream body walks rho outside the
// run site of rho, in every form and pass of a parse, with recovery on or off, so that each counts the
// same units (spec/runtime/parsing.md#run-sites); in a Document it resumes the run of rho where it can.
// The stream body of a typed rule only records and replays: a typed stream parse converts the elements
// of the Node stream body. The checkpoint holds Node values in a Node parse and typed values in a typed
// one. The resume re-enters the start rule's body at its original start and walks the path from the
// body to rho: a sequence on the path replays the items before the item on the path, with their
// recorded values, ends and captures, so the positions and the captures of the path are those of the
// strict pass. rho then takes the iteration count, the variables and, in a batch parse, the values of
// the elements before the commit point, moves to the commit point, and continues with the next
// iteration, or with the rest of the start rule when it ended at the commit point. Recording and
// replaying charge no units, and a pass that keeps no checkpoints records none.

// checkpointMode is what the top call of the start rule does with the checkpoint (checkpoints.mode).
type checkpointMode uint8

const (
	// checkpointNone: the pass keeps no checkpoint, or its streaming repetition has taken the state of
	// the commit point.
	checkpointNone checkpointMode = iota
	// checkpointRecord: the strict pass records the checkpoint at each commit point.
	checkpointRecord
	// checkpointResume: the recovery pass resumes the top call from the checkpoint; it returns to
	// checkpointNone when rho has taken the state of the commit point (ResumeStream).
	checkpointResume
)

// checkpoints is the state of the checkpoints of a parse: the checkpoint ck of the top call of the
// rule of Id start, and what that call does with it. kept is the memory of the strict pass that the
// checkpoint a recovery pass resumes from keeps reachable, which the memory count of the parse holds
// until it ends (checkpointBytes): the checkpoint, and, when it holds values, the storage of the strict
// pass's values, as the strict memo entries that a recovery pass reads keep it.
//
// stop is set when a memory check of the strict pass released the checkpoint (dropCheckpoint). ck is
// then nil, and the pass records no later one. stop is the memory stop that the parse returns in place
// of the recovery pass (stopReleased).
type checkpoints struct {
	ck    *streamCheckpoint
	mode  checkpointMode
	start int
	kept  uint64
	stop  *sxirruntime.LimitError
}

// streamCheckpoint is the checkpoint of the top call of a start rule with a #stream repetition at its
// last commit point.
type streamCheckpoint struct {
	// items holds the value and the end of each item before the item on the path of each sequence
	// on the path, in the order in which the strict pass matched them; slots holds the values of
	// the captures that those items made, in the same order. next and nextSlot are the next ones a
	// resume replays.
	items          []checkpointItem
	slots          []any
	next, nextSlot int
	// pos is the commit point, count the number of elements of rho that matched before it, and
	// empty reports that the last of them matched the empty string, which ends the repetition.
	pos, count int
	empty      bool
	// env is the environment of the variables at the commit point.
	env *Env
	// elems holds, in a batch parse, the values of the elements before the commit point, which the
	// list of rho holds again when the recovery pass resumes. A stream delivered them.
	elems []any
}

// checkpointItem is an item that a sequence on the path matched before the item on the path.
type checkpointItem struct {
	v   any
	end int
}

// SetStreamBody makes the top call of r run body (Rule.forTop), the copy of r that the stream parses of
// r run, whose own top call runs itself.
//
// SetStreamBody is for generated parsers; not a stable API.
func SetStreamBody(r, body *Rule) { r.top, body.top = body, body }

// forTop returns the rule that the top call of a parse from r runs on p: its stream body when r has one,
// and r otherwise. That holds for every parse, with recovery on or off, so that each counts the same
// units (spec/runtime/parsing.md#run-sites). In a Document the stream body resumes the run of the
// repetition where it can (ResumeOn). A start rule that no rule calls has a stream body only where a
// pass delivers elements or keeps checkpoints: its one call makes the only walk of the repetition,
// which a run site counts and keeps as no site does.
func (r *Rule) forTop(p *Parser) *Rule {
	if r.top != nil {
		return r.top.forParse(p)
	}
	return r.forParse(p)
}

// keepCheckpoints makes the strict pass on p of a parse from r record the checkpoint of the top call
// of r at each commit point, if a recovery pass follows it when it fails with a syntax error
// (recovers) and r has a streaming repetition (Rule.top). A strict-only parse keeps none.
func (p *Parser) keepCheckpoints(r *Rule, recovers bool) {
	if !recovers || r.top == nil {
		return
	}
	p.ckpt = checkpoints{ck: &streamCheckpoint{}, mode: checkpointRecord, start: r.Id}
}

// resumeAt makes q, the parser of the recovery pass after the strict pass on p, resume the top call
// of its start rule from the checkpoint that p recorded (takeCheckpoints), and leaves p without it. It
// returns the commit point, or -1 when the recovery pass starts at the beginning of the input.
func (q *Parser) resumeAt(p *Parser) int {
	c := p.takeCheckpoints()
	if c.ck == nil {
		return -1
	}
	q.ckpt = c
	return c.ck.pos
}

// takeCheckpoints returns the state from which the recovery pass after the strict pass on p resumes
// the top call of its start rule, and leaves p without it: that of the checkpoint that p recorded, if
// an element of the streaming repetition matched before the strict pass failed, and otherwise the
// zero state, with which the recovery pass starts at the beginning of the input.
func (p *Parser) takeCheckpoints() checkpoints {
	c := p.ckpt
	p.ckpt = checkpoints{}
	if c.ck == nil || c.ck.count == 0 {
		return checkpoints{}
	}
	c.ck.next, c.ck.nextSlot = 0, 0
	c.mode = checkpointResume
	c.kept = p.strictKept(c.ck)
	return c
}

// evaluatesTop reports whether the call at the position that found the memo entry of the rule of ID
// rule, a success (ok) that ends at end or a failure, evaluates the rule instead of reusing the entry:
// it is the top call of the start rule of a strict pass of a Document that keeps checkpoints, and the
// entry is no success that reaches the end of the input, which the parse needs. The evaluation
// records the checkpoint that the recovery pass resumes from (spec/runtime/documents.md#recovery).
func (p *Parser) evaluatesTop(rule int32, ok bool, end int32) bool {
	return p.ckpt.mode == checkpointRecord && int(rule) == p.ckpt.start && p.Depth == 0 && p.Pos == 0 && !(ok && int(end) == p.n)
}

// strictKept returns the memory of the strict pass on p that the checkpoint ck keeps reachable for
// the recovery pass (checkpoints.kept), when the parse counts memory: the bytes of ck (bytesOf), and, if
// it holds a value, the storage of the strict pass's values (strictValueBytes), unless the strict
// entries that the recovery pass reads count it already (BudgetControl.sharedValues). p is
// still attached to the control (attachMemory).
func (p *Parser) strictKept(ck *streamCheckpoint) uint64 {
	c := p.Control.memoryControl()
	if c == nil || c.memP != p {
		return 0
	}
	n := p.bytesOf(ck)
	if ck.holdsValues() && !c.sharedValues {
		n = saturatingAdd(n, p.strictValueBytes(c))
		c.sharedValues = true
	}
	return n
}

// strictValueBytes returns the storage of the values of the strict pass on p, which a value that the
// recovery pass reads may keep: the chunks that the pass took and the values that c counted itself,
// with what the commits of a stream let go of that a memo entry may still reference
// (memoryCounts.pending).
func (p *Parser) strictValueBytes(c *BudgetControl) uint64 {
	return saturatingAdd(p.memUsed+p.memKept, saturatingAdd(c.values, c.pending))
}

// checkpointBytes returns the memory that the count of the parse holds for its checkpoint: in the
// strict pass, from the first commit point on, the checkpoint itself (bytesOf), whose values the pass
// counts where it takes their storage, and in a recovery pass that resumed from one what it keeps of
// the strict pass (checkpoints.kept), until the parse ends.
func (p *Parser) checkpointBytes() uint64 {
	if ck := p.ckpt.ck; p.ckpt.mode == checkpointRecord && ck != nil && ck.count > 0 {
		return p.bytesOf(ck)
	}
	return p.ckpt.kept
}

// bytesOf returns the bytes of the checkpoint ck of p: the struct, its lists by their capacity, and the
// variables at the commit point as heldBytes counts the environment in use.
func (p *Parser) bytesOf(ck *streamCheckpoint) uint64 {
	n := uint64(unsafe.Sizeof(*ck)) + uint64(cap(ck.items))*uint64(unsafe.Sizeof(checkpointItem{})) + uint64(cap(ck.slots)+cap(ck.elems))*anyBytes
	if ck.env != nil && (p.g == nil || ck.env != p.g.initEnv) {
		n += uint64(p.envDepth+1) * envNodeBytes
	}
	return n
}

// dropCheckpoint releases the checkpoint of a strict pass whose memory count used passes the limit, and
// reports whether there was one: after the first commit point the recovery pass resumes there, so
// without the checkpoint there is none. The strict pass goes on alone and records no later checkpoint,
// and if it fails with a syntax error, the parse ends with the memory stop of the recovery pass
// (stopReleased), with the count just before the release and the rise of the count that the check found.
func (p *Parser) dropCheckpoint(limit, used, rise uint64) bool {
	if ck := p.ckpt.ck; p.ckpt.mode != checkpointRecord || ck == nil || ck.count == 0 {
		return false
	}
	p.ckpt.ck = nil
	p.ckpt.stop = &sxirruntime.LimitError{Kind: sxirruntime.LimitMemory, Limit: limit, Used: used, Requested: rise, Pass: sxirinstrument.PassRecovery}
	return true
}

// stopReleased ends the parse with the memory stop of the recovery pass that would follow the strict
// pass on p, which failed with a syntax error, if that pass released its checkpoint (dropCheckpoint).
func (p *Parser) stopReleased() {
	if e := p.ckpt.stop; e != nil {
		p.Control.stopMemory(e)
	}
}

// holdsValues reports whether the checkpoint holds a value of the strict pass.
func (ck *streamCheckpoint) holdsValues() bool {
	for _, it := range ck.items {
		if it.v != nil {
			return true
		}
	}
	for _, v := range ck.slots {
		if v != nil {
			return true
		}
	}
	return len(ck.elems) > 0
}

// callTop makes the top call of the rule r of a pass at the position: the call of r.forTop. A
// recovery pass that resumes continues the call of its strict pass from the checkpoint instead,
// which charges no unit of a call: it continues the evaluation of the call that the strict pass
// made and charged, so it neither enters the memo nor stores in it, which no later call of the
// start rule at the start of the input could read either. An observed parse reports the call as it
// reports any other.
func (p *Parser) callTop(r *Rule) (*valueimpl.Node, bool) {
	r = r.forTop(p)
	if p.ckpt.mode != checkpointResume {
		return p.Call(r, 0)
	}
	if usedFeatures&featureObserve != 0 && p.Observation != nil {
		p.Observation.Enter(r.Name, p.Pos, 0)
		h := p.ExaminedBegin()
		v, ok := p.resumeTop(r)
		x := p.ExaminedEnd(h)
		p.Observation.Exit(ok, p.Pos, x)
		return v, ok
	}
	return p.resumeTop(r)
}

// resumeTop evaluates the rule r for a top call that resumes (callTop).
func (p *Parser) resumeTop(r *Rule) (*valueimpl.Node, bool) {
	if len(r.Scope) == 0 && !r.FreshFrame {
		return p.invokePlainBody(r, 0)
	}
	start, rec, mm := p.Pos, len(p.Recovered), p.MissingLen()
	v, ok := p.invoke(r, 0)
	if !ok {
		p.Pos = start
		p.Recovered = p.Recovered[:rec]
		p.ResetMissing(mm)
	}
	return v, ok
}

// topCall reports whether the call of the rule of Id id, recursive if rec, is the top call of the
// start rule of the checkpoints.
func (p *Parser) topCall(id int, rec bool) bool {
	return p.ckpt.start == id && (!rec || p.Depth == 1)
}

// CheckpointsIn reports whether the call of the rule of Id id, recursive if rec, records the
// checkpoint: it is the top call of the start rule of a strict pass that keeps checkpoints.
//
// CheckpointsIn is for generated parsers; not a stable API.
func (p *Parser) CheckpointsIn(id int, rec bool) bool {
	return p.ckpt.mode == checkpointRecord && p.topCall(id, rec)
}

// ResumesIn reports whether the call of the rule of Id id, recursive if rec, resumes from the
// checkpoint: it is the top call of the start rule of a recovery pass that resumes, before its
// streaming repetition has taken the state of the commit point.
//
// ResumesIn is for generated parsers; not a stable API.
func (p *Parser) ResumesIn(id int, rec bool) bool {
	return p.ckpt.mode == checkpointResume && p.topCall(id, rec)
}

// CheckpointItem records v, the value of an item that a sequence on the path matched before the
// item on the path, and its end, the position.
//
// CheckpointItem is for generated parsers; not a stable API.
func (p *Parser) CheckpointItem(v *valueimpl.Node) { p.checkpointItem(v) }

// checkpointItem records v and the position, unless the strict pass released its checkpoint.
func (p *Parser) checkpointItem(v any) {
	if ck := p.ckpt.ck; ck != nil {
		ck.items = append(ck.items, checkpointItem{v: v, end: p.Pos})
	}
}

// CheckpointSlot records v, the value of a capture that the item recorded last made.
//
// CheckpointSlot is for generated parsers; not a stable API.
func (p *Parser) CheckpointSlot(v *valueimpl.Node) { p.checkpointSlot(v) }

// checkpointSlot records v, unless the strict pass released its checkpoint.
func (p *Parser) checkpointSlot(v any) {
	if ck := p.ckpt.ck; ck != nil {
		ck.slots = append(ck.slots, v)
	}
}

// RestoreItem returns the value of the next item that the resume replays and moves to its end.
//
// RestoreItem is for generated parsers; not a stable API.
func (p *Parser) RestoreItem() *valueimpl.Node {
	v, _ := p.restoreItem().(*valueimpl.Node)
	return v
}

// restoreItem returns the value of the next item that the resume replays and moves to its end.
func (p *Parser) restoreItem() any {
	ck := p.ckpt.ck
	it := ck.items[ck.next]
	ck.next++
	p.Pos = it.end
	return it.v
}

// RestoreSlot returns the value of the next capture that the resume replays.
//
// RestoreSlot is for generated parsers; not a stable API.
func (p *Parser) RestoreSlot() *valueimpl.Node {
	v, _ := p.restoreSlot().(*valueimpl.Node)
	return v
}

// restoreSlot returns the value of the next capture that the resume replays.
func (p *Parser) restoreSlot() any {
	ck := p.ckpt.ck
	v := ck.slots[ck.nextSlot]
	ck.nextSlot++
	return v
}

// Checkpoint records the checkpoint of the commit point at the position, the end of the count-th
// element v of the streaming repetition, which matched the empty string if empty. A parse that
// builds the value of the repetition (keep) and does not deliver its elements keeps v, for the list
// of the repetition that the recovery pass continues.
//
// Checkpoint is for generated parsers; not a stable API.
func (p *Parser) Checkpoint(count int, empty bool, v *valueimpl.Node, keep bool) {
	p.checkpoint(count, empty, keep && (p.Stream == nil || p.Stream.Emit == nil), v)
}

// checkpoint records the checkpoint of the commit point at the position after count elements, the
// last of which matched the empty string if empty, and keeps v, the last element, if keep. A strict
// pass that released its checkpoint records none.
func (p *Parser) checkpoint(count int, empty, keep bool, v any) {
	ck := p.ckpt.ck
	if ck == nil {
		return
	}
	ck.pos, ck.count, ck.empty, ck.env = p.Pos, count, empty, p.Env
	if keep {
		ck.elems = append(ck.elems, v)
	}
}

// ResumeStream makes the streaming repetition take the state of the commit point of the checkpoint:
// the position and the variables, and pushes on the stack of gathered values the elements before it
// that the strict pass kept (Checkpoint). It returns the number of elements before the commit point,
// and whether the repetition ended there, at max elements (-1 for no bound) or after an empty
// element. The resume ends here: the rest of the call runs as in any recovery pass.
//
// ResumeStream is for generated parsers; not a stable API.
func (p *Parser) ResumeStream(max int) (count int, ended bool) {
	for _, v := range p.ckpt.ck.elems {
		p.KidStack = append(p.KidStack, v.(*valueimpl.Node))
	}
	return p.resumeStream(max)
}

// resumeStream makes the streaming repetition take the position and the variables of the commit
// point, ends the resume, and returns ResumeStream's results.
func (p *Parser) resumeStream(max int) (count int, ended bool) {
	ck := p.ckpt.ck
	p.Pos, p.Env = ck.pos, ck.env
	p.ckpt.mode = checkpointNone
	return ck.count, ck.empty || max >= 0 && ck.count >= max
}

// SetTStreamBody makes the top call of the typed rule r run body (callTop), the copy of r with its
// stream body, whose own top call runs itself.
//
// SetTStreamBody is for generated parsers; not a stable API.
func SetTStreamBody(r, body *TRule) { r.top, body.top = body, body }

// TraceTRule returns the traced copy of the typed rule r, as TraceTRules does for a table.
//
// TraceTRule is for generated parsers; not a stable API.
func TraceTRule(r *TRule) *TRule {
	t := new(TRule)
	*t = *r
	t.Body, t.OperatorsRule, t.Entry = nil, nil, nil
	tracedCopies.Store(r, t)
	tracedCopies.Store(t, t)
	return t
}

// keepStrictPass makes the memory count of the recovery pass on q, which resumes from a checkpoint
// of the strict pass on p or reads typed entries with values that p handed to it
// (TParser.handStrictEntries), hold what p holds (checkpoints.kept): a typed parse keeps p, whose
// arenas and the chunks of ext hold those typed values, until it ends. p is still attached to the
// control.
func (q *TParser) keepStrictPass(p *TParser) {
	c := p.Control.memoryControl()
	if c == nil || c.memT != p {
		return
	}
	n := p.heldBytes()
	if c.memExt != nil {
		n = saturatingAdd(n, c.memExt.MemoryBytes())
	}
	q.ckpt.kept = saturatingAdd(q.ckpt.kept, n)
}

// keepCheckpoints is Parser.keepCheckpoints for the typed rule r.
func (p *TParser) keepCheckpoints(r *TRule, recovers bool) {
	if !recovers || r.top == nil {
		return
	}
	p.ckpt = checkpoints{ck: &streamCheckpoint{}, mode: checkpointRecord, start: r.Id}
}

// callTop is Parser.callTop for the typed rule r, which a typed entry point runs through its Entry
// when the top call runs no stream body.
func (p *TParser) callTop(r *TRule) (any, bool) {
	if r.top != nil {
		r = r.top.forParse(p.Parser)
	} else if r.Entry != nil {
		return r.Entry(p)
	}
	if p.ckpt.mode != checkpointResume {
		return p.Call(r, 0)
	}
	if usedFeatures&featureObserve != 0 && p.Observation != nil {
		p.Observation.Enter(r.Name, p.Pos, 0)
		h := p.ExaminedBegin()
		v, ok := p.resumeTop(r)
		x := p.ExaminedEnd(h)
		p.Observation.Exit(ok, p.Pos, x)
		return v, ok
	}
	return p.resumeTop(r)
}

// resumeTop is Parser.resumeTop for the typed rule r.
func (p *TParser) resumeTop(r *TRule) (any, bool) {
	start, rec, mm := p.Pos, len(p.Recovered), p.MissingLen()
	v, ok := p.invoke(r, 0)
	if !ok {
		p.Pos = start
		p.Recovered = p.Recovered[:rec]
		p.ResetMissing(mm)
	}
	return v, ok
}

// CheckpointItem is Parser.CheckpointItem for a typed value.
//
// CheckpointItem is for generated parsers; not a stable API.
func (p *TParser) CheckpointItem(v any) { p.checkpointItem(v) }

// CheckpointSlot is Parser.CheckpointSlot for a typed value.
//
// CheckpointSlot is for generated parsers; not a stable API.
func (p *TParser) CheckpointSlot(v any) { p.checkpointSlot(v) }

// RestoreItem is Parser.RestoreItem for a typed value.
//
// RestoreItem is for generated parsers; not a stable API.
func (p *TParser) RestoreItem() any { return p.restoreItem() }

// RestoreSlot is Parser.RestoreSlot for a typed value.
//
// RestoreSlot is for generated parsers; not a stable API.
func (p *TParser) RestoreSlot() any { return p.restoreSlot() }

// Checkpoint is Parser.Checkpoint for a typed value. A typed parse delivers no element, so it keeps
// v whenever it builds the value of the repetition (keep).
//
// Checkpoint is for generated parsers; not a stable API.
func (p *TParser) Checkpoint(count int, empty bool, v any, keep bool) {
	p.checkpoint(count, empty, keep, v)
}

// ResumeStream is Parser.ResumeStream for the stack of gathered typed values.
//
// ResumeStream is for generated parsers; not a stable API.
func (p *TParser) ResumeStream(max int) (count int, ended bool) {
	p.KidStack = append(p.KidStack, p.ckpt.ck.elems...)
	return p.resumeStream(max)
}

// seedRecovered makes e, the error of the strict pass, the first error that the recovery pass on p
// records: its first diagnostic in a stream, delivered with the first element of the recovery pass,
// or at its end when it delivers none (spec/runtime/streaming.md#recovery-in-a-stream). No
// backtracking reaches before it.
func (p *Parser) seedRecovered(e *sxirvalue.SyntaxError) {
	p.Recovered = append(p.Recovered, recEntry{err: e})
}
