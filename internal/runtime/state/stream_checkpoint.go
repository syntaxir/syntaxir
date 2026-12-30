package state

import (
	"slices"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/value"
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
// The resume re-enters the start rule's body at its original start and walks the path from the body
// to rho (core.StreamPath). Only sequences, captures and the attributes @error and @diagnostic stand
// on that path, and none of them reads input before its child. A sequence on the path replays the
// items before the item on the path: it takes each one's recorded value and end, and records again
// the captures that the item made, so the positions and the captures of the path are those of the
// strict pass. rho then takes the iteration count, the variables and, in a batch parse, the values
// of the elements before the commit point, moves to the commit point, and continues with the next
// iteration, or with the rest of the start rule when it ended at the commit point. The checkpoint
// holds a value of each item before rho on the path and the slot values that those items captured,
// a constant of the grammar in entries, and in a batch parse the values of the elements before the
// commit point, which the batch parse holds anyway. Recording and replaying charge no units.

// checkpointMode is what the top call of the start rule does with the checkpoint (Parser.ckMode).
type checkpointMode uint8

const (
	// checkpointNone: the parse keeps no checkpoint, or its top call has not begun.
	checkpointNone checkpointMode = iota
	// checkpointTop: the top call keeps no checkpoint and runs the same body as one that does
	// (TopBody), so that the walk of rho counts the same units with recovery on and off.
	checkpointTop
	// checkpointRecord: the strict pass records the checkpoint at each commit point.
	checkpointRecord
	// checkpointResume: the recovery pass resumes the top call from the checkpoint; it returns to
	// checkpointTop when rho has taken the state of the commit point (ResumeStream).
	checkpointResume
)

// StreamCheckpoint is the checkpoint of the top call of a start rule with a #stream repetition at its
// last commit point.
type StreamCheckpoint struct {
	// items holds the value and the end of each item before the item on the path of each sequence
	// on the path, in the order in which the strict pass matched them; slots holds the values of
	// the captures that those items made, in the same order. next and nextSlot are the next ones a
	// resume replays.
	items          []checkpointItem
	slots          []*valueimpl.Node
	next, nextSlot int
	// pos is the commit point, count the number of elements of rho that matched before it, and
	// empty reports that the last of them matched the empty string, which ends the repetition.
	pos, count int
	empty      bool
	// env is the environment of the variables at the commit point, and initial reports that no variable
	// was rebound there: env is then the initial environment of the strict pass's program, for which a
	// recovery pass, whose program can be another, takes that of its own (ResumeStream).
	env     *Env
	initial bool
	// elems holds, in a batch parse, the values of the elements before the commit point, which the
	// list of rho holds again when the recovery pass resumes. A stream delivered them.
	elems []*valueimpl.Node
}

// checkpointItem is an item that a sequence on the path matched before the item on the path: its value
// and its end, with the line and column of the end in a reader parse, whose recovery pass does not
// read the input there again (resumeCommits).
type checkpointItem struct {
	v         *valueimpl.Node
	end       int
	line, col int
}

// checkpointBytes returns the bytes of the checkpoint of p, which count against the memory limit
// (spec/runtime/parsing.md#memory-limit) from the commit point that takes it, 0 before: the record,
// its lists, which only grow, by what they hold, and the variables at the commit point as heldBytes counts those in
// use. The values that it refers to are not among them: the strict pass counts them where it takes
// their storage, and TakeCheckpoint keeps them counted for the recovery pass.
func (p *Parser) checkpointBytes() uint64 {
	ck := p.ck
	if ck == nil || ck.count == 0 || p.tune.PassMut == PassUncountedCheckpoint {
		return 0
	}
	n := uint64(unsafe.Sizeof(*ck)) + uint64(len(ck.items))*uint64(unsafe.Sizeof(checkpointItem{}))
	n += uint64(len(ck.slots)+len(ck.elems)) * ptrBytes
	if !ck.initial {
		n += uint64(p.envLevels+1) * envNodeBytes
	}
	return n
}

// holdsValues reports whether the checkpoint refers to a value of the strict pass.
func (ck *StreamCheckpoint) holdsValues() bool {
	return len(ck.elems) > 0 || slices.ContainsFunc(ck.slots, func(v *valueimpl.Node) bool { return v != nil }) ||
		slices.ContainsFunc(ck.items, func(it checkpointItem) bool { return it.v != nil })
}

// Count returns the number of elements of the streaming repetition before the commit point of the
// checkpoint: 0 when no element matched, in which case the recovery pass starts at the beginning
// of the input.
func (ck *StreamCheckpoint) Count() int {
	if ck == nil {
		return 0
	}
	return ck.count
}

// Pos returns the commit point of the checkpoint.
func (ck *StreamCheckpoint) Pos() int { return ck.pos }

// KeepCheckpoints makes the strict pass on p record the checkpoint of the top call of its start rule
// at each commit point, if the rule has a streaming repetition (CallTop).
func (p *Parser) KeepCheckpoints() {
	p.ck, p.ckMode = &StreamCheckpoint{}, checkpointRecord
}

// TakeCheckpoint returns the checkpoint that the strict pass on p recorded, or nil when no element
// of the streaming repetition matched, and leaves p without one. The storage of the values that the
// checkpoint refers to stays counted under c, the control of the parse, until the parse ends: a value
// keeps its chunk, so that is the storage of the strict pass's values, of which a stream that delivers
// its elements has only what it keeps from before its repetition. A nil c counts nothing, for a parse
// without a control and one that counts that storage itself.
func (p *Parser) TakeCheckpoint(c *BudgetControl) *StreamCheckpoint {
	ck := p.ck
	p.ck, p.ckMode = nil, checkpointNone
	if ck == nil || ck.count == 0 {
		return nil
	}
	if c != nil && c.memP == p && p.tune.PassMut != PassUncountedCheckpoint && ck.holdsValues() {
		n := p.strictValueBytes(c)
		if StreamPrefixIsolation && p.Emit != nil {
			n = p.MemKept
		}
		p.shareValues(c, n)
	}
	return ck
}

// BeginResume makes the recovery pass on p resume the top call of its start rule from the
// checkpoint ck, which the strict pass recorded at its last commit point (CallTop).
func (p *Parser) BeginResume(ck *StreamCheckpoint) {
	ck.next, ck.nextSlot = 0, 0
	p.ck, p.ckMode = ck, checkpointResume
}

// CallTop makes the top call of the start rule r of a parse at the position. When r has a streaming
// repetition, the call walks it outside the run site of the repetition, in every form and pass of a
// parse, so that it counts the same units in each (spec/runtime/parsing.md#run-sites): it runs the
// body that TopBody selects, in which a Document still resumes the run of a repetition that it can
// resume. A pass that keeps checkpoints (KeepCheckpoints) records them in the call when r has a
// streaming repetition, and a recovery pass that resumes (BeginResume) continues the call of its
// strict pass from the checkpoint instead. The resume charges no unit of a call: it continues the
// evaluation of the call that the strict pass made and charged, so it neither enters the memo nor
// stores in it, which no later call of the start rule at the start of the input could read either. A
// traced parse reports the call as it reports any other.
func (p *Parser) CallTop(r *Rule) (*valueimpl.Node, bool) {
	switch {
	case !r.Stream:
		p.ck, p.ckMode = nil, checkpointNone
		return p.Call(r, 0)
	case p.ckMode != checkpointNone:
	case p.Runs != nil && p.tune.DocPassMut == DocPassTopRunSite:
		return p.Call(r, 0)
	default:
		p.ckMode = checkpointTop
	}
	p.StreamID = r.ID
	if p.ckMode != checkpointResume {
		return p.Call(r, 0)
	}
	// The checkpoint's position is the commit point of the pass: it reads no entry of the strict
	// memo before it (MemoLookup).
	p.CommitPoint = max(p.CommitPoint, p.ck.pos)
	if p.Tr != nil {
		p.TraceEnter(r, 0)
		v, ok := p.resumeTop(r)
		p.TraceExit(v, ok)
		return v, ok
	}
	return p.resumeTop(r)
}

// resumeTop evaluates the start rule r for a top call that resumes (CallTop).
func (p *Parser) resumeTop(r *Rule) (*valueimpl.Node, bool) {
	if len(r.Scope.Names) == 0 {
		return p.InvokePlain(r, 0)
	}
	return p.invoke(r, 0)
}

// top reports whether the call of the rule of ID id, recursive if rec, is the top call of the start
// rule of the parse, as StreamsIn decides it for a stream.
func (p *Parser) top(id int, rec bool) bool { return p.StreamID == id && (!rec || p.Depth == 1) }

// CheckpointsIn reports whether the call of the rule of ID id, recursive if rec, records the
// checkpoint: it is the top call of the start rule of a strict pass that keeps checkpoints.
func (p *Parser) CheckpointsIn(id int, rec bool) bool {
	return p.ckMode == checkpointRecord && p.top(id, rec)
}

// ResumesIn reports whether the call of the rule of ID id, recursive if rec, resumes from the
// checkpoint: it is the top call of the start rule of a recovery pass that resumes, before its
// streaming repetition has taken the state of the commit point.
func (p *Parser) ResumesIn(id int, rec bool) bool {
	return p.ckMode == checkpointResume && p.top(id, rec)
}

// TopBody reports whether the call of the rule of ID id, recursive if rec, runs the body whose
// streaming repetition is no run site and can deliver its elements, record the checkpoint or resume
// from it: it is the top call of the start rule (CallTop) or delivers the elements (StreamsIn).
func (p *Parser) TopBody(id int, rec bool) bool {
	return p.StreamsIn(id, rec) || p.ckMode != checkpointNone && p.top(id, rec)
}

// CheckpointItem records v, the value of an item that a sequence on the path matched before the
// item on the path, and its end, the position. Like CheckpointSlot and Checkpoint, it does nothing in
// a pass that has dropped its checkpoint (dropKept), which a top call that began to record does not
// notice.
func (p *Parser) CheckpointItem(v *valueimpl.Node) {
	if p.ck == nil {
		return
	}
	it := checkpointItem{v: v, end: p.Pos}
	if p.anchored != nil {
		it.line, it.col = p.lineCol(p.Pos)
	}
	p.ck.items = append(p.ck.items, it)
}

// CheckpointSlot records v, the value of a capture that the item recorded last made.
func (p *Parser) CheckpointSlot(v *valueimpl.Node) {
	if p.ck != nil {
		p.ck.slots = append(p.ck.slots, v)
	}
}

// RestoreItem returns the value of the next item that the resume replays and moves to its end.
func (p *Parser) RestoreItem() *valueimpl.Node {
	ck := p.ck
	it := ck.items[ck.next]
	ck.next++
	p.Pos = it.end
	return it.v
}

// RestoreSlot returns the value of the next capture that the resume replays.
func (p *Parser) RestoreSlot() *valueimpl.Node {
	ck := p.ck
	v := ck.slots[ck.nextSlot]
	ck.nextSlot++
	return v
}

// Checkpoint records the checkpoint of the commit point at the position, the end of the count-th
// element v of the streaming repetition, which matched the empty string if empty. A parse that
// builds the value of the repetition (keep) and does not deliver its elements keeps v, for the list
// of the repetition that the recovery pass continues. A reader parse that keeps input for its recovery
// pass keeps it from the unit before the commit point, which a line-start anchor reads.
func (p *Parser) Checkpoint(count int, empty bool, v *valueimpl.Node, keep bool) {
	ck := p.ck
	if ck == nil {
		return
	}
	ck.pos, ck.count, ck.empty = p.Pos, count, empty
	ck.env, ck.initial = p.Env, p.Env == p.initEnv && p.tune.PassMut != PassForeignInitEnv
	if keep && p.Emit == nil {
		ck.elems = append(ck.elems, v)
	}
	if p.reread != nil {
		p.keepRereadFrom(p.Pos - 1)
	}
}

// ResumeStream makes the streaming repetition take the state of the commit point of the checkpoint:
// the position and the variables, and pushes on the stack of gathered values the elements before it
// that the strict pass kept (Checkpoint). It returns the number of elements before the commit point,
// and whether the repetition ended there, at most elements (max, -1 for no bound) or after an empty
// element. The resume ends here: the rest of the call runs as in any recovery pass.
func (p *Parser) ResumeStream(max int) (count int, ended bool) {
	ck := p.ck
	p.Pos, p.Env = ck.pos, ck.env
	if ck.initial {
		p.Env = p.initEnv
	}
	p.KidStack = append(p.KidStack, ck.elems...)
	p.ckMode = checkpointTop
	return ck.count, ck.empty || max >= 0 && ck.count >= max
}

// StreamResume returns the checkpoint from which the recovery pass on p resumes (BeginResume), or nil
// when it starts at the beginning of the input.
func (p *Parser) StreamResume() *StreamCheckpoint {
	if p.ckMode != checkpointResume {
		return nil
	}
	return p.ck
}

// SeedRecovered makes e, the error of the strict pass, the first diagnostic of the recovery pass of a
// stream on p (spec/runtime/streaming.md#recovery-in-a-stream): its first report delivers e before
// the errors it recovered (ReportRecovered). e stays out of Recovered, so that a call that began
// before the first commit, such as the top call of the start rule, keeps a mark within the record
// when the commit settles the errors before it, and so that no memo entry holds e. The parse's error
// leads with e (passes.outcome).
func (p *Parser) SeedRecovered(e *value.SyntaxError) {
	p.seed = e
}
