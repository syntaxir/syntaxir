package state

import (
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// The passes of a parse with recovery enabled (spec/runtime/parsing.md#strict-first-recovery): the
// strict pass, the parse with recovery off, and, when it fails with a syntax error, the recovery
// pass, the parse with recovery on, from fresh state over the same input and under the same budget
// control. The engine's driver runs them; these are the pieces of the run-time state that it moves
// from one pass to the other.

// RecoveryEnabled reports whether a parse of prog from the start rule start with the options o has
// recovery enabled, which is when its strict pass can differ from its recovery pass: its options do
// not turn recovery off, and the start rule reaches a #recover whose expression can fail by the
// analysis of the recovery program that the parse runs. Without insertion (a zero MissingTokens
// limit) that is the program without insertion (program.Rule.Recovers); with a positive limit it is
// the insertion program (program.Rule.RecoversIns), and a #missing that the rule reaches enables
// recovery too (program.Rule.Missing). A program loaded from a compiled grammar reads these facts
// from the marks of its modules (program.Program.RecoveryFacts). A parse with recovery enabled runs
// a strict pass first and the recovery pass only after a failed strict pass. Any other parse is its
// own pass.
func RecoveryEnabled(o ParseOptions, prog *SharedProgram, start string) bool {
	if o.NoRecovery {
		return false
	}
	missing, recovers, recoversIns := prog.RecoveryFacts(start)
	if o.MissingTokens > 0 {
		return recoversIns || missing
	}
	if o.Tune.PassMut == PassRecoveryBitsJoined {
		return recovers || recoversIns
	}
	return recovers
}

// KeepForReread makes the strict pass of a reader parse keep what its watermark lets go and its
// recovery pass reads again (Input.reread): the units that it drops, when units holds (a source
// that is not read again), and the entries of the rules among rules, the rules of the strict program
// by ID, for which reads reports true, that its memo prunes or stores below the commit point: the
// rules whose entries the recovery pass may take. It keeps them from where the recovery pass starts:
// the start of the input or, once the strict pass has a checkpoint, its commit point, and for the
// units the unit before it (keepRereadFrom). From there to the end of the strict pass, the recovery
// pass then finds the input and the strict entries that a parse of a string finds
// (spec/proofs/strict-first.md, (D6)). The window of the strict pass stays that of the parse with
// recovery off; its memory count holds what it keeps too, as long as that keeps it within the limit.
func (p *Parser) KeepForReread(units bool, rules []*Rule, reads func(*Rule) bool) {
	r := &rereadUnits{units: units, line: 1, col: 1}
	for _, rule := range rules {
		if rule == nil || !reads(rule) {
			continue
		}
		if r.keep == nil {
			r.keep = make([]bool, len(rules))
		}
		r.keep[rule.ID] = true
	}
	p.reread = nil
	if units || r.keep != nil {
		p.reread = r
	}
}

// rereadReuse is the largest buffer of kept units, in units, that keepRereadFrom empties for reuse.
const rereadReuse = 4096

// keepRereadFrom drops what is kept for the recovery pass (KeepForReread) from before a commit point,
// since that pass resumes there: the units below pos, a position at or above the floor of the input,
// and the entries, which all lie below the commit point.
func (p *Parser) keepRereadFrom(pos int) {
	r := p.reread
	r.memo, r.keyBytes = nil, 0
	if pos <= r.start {
		return
	}
	r.start = pos // its line and column are recorded when the watermark passes it (keepUnits)
	if cap(r.bs)+cap(r.rs) > rereadReuse {
		r.bs, r.rs = nil, nil // the count holds the units by their length
	}
	r.bs, r.rs = r.bs[:0], r.rs[:0]
}

// keepUnits adds the units [r.end, f) of the window of in, which a watermark that moves to f lets go,
// to the kept units, but for those below the start of the kept units, whose line and column it records
// while the window still holds it. It keeps none when the source is read again.
func (r *rereadUnits) keepUnits(in *Input, f int) {
	if from := max(r.end, r.start); r.units && from < f {
		if from == r.start {
			r.line, r.col = in.lineCol(from)
		}
		if in.Unit == input.Bytes {
			r.bs = append(r.bs, in.Bs[from-in.Base:f-in.Base]...)
		} else {
			r.rs = append(r.rs, in.In[from-in.Base:f-in.Base]...)
		}
	}
	r.end = f
}

// keeps reports whether the parse keeps the entries of the rule with the ID id for its recovery
// pass.
func (r *rereadUnits) keeps(id int32) bool {
	return r != nil && int(id) < len(r.keep) && r.keep[id]
}

// keepEntry keeps a copy of e, an entry of the parse's memo that a prune or a store leaves below the
// base of that memo, with the key k, when the rule of e is one that the parse keeps entries of: a
// copy, as the entry stays in the memo or an anchor for the strict pass. A copy replaces the one
// kept under the same key, as the store that it follows replaced the entry.
func (p *Parser) keepEntry(k MemoKey, e *MemoEntry) {
	r := p.reread
	if !r.keeps(e.Rule) || e.Growing || p.tune.ShareMut == ShareCommitDrop {
		return
	}
	if p.ck.Count() > 0 && k.Pos < p.ck.pos {
		return // the recovery pass resumes after it
	}
	if r.memo == nil {
		r.memo = &MemoTable{}
	}
	if _, found := r.memo.Get(k); !found {
		r.keyBytes += uint64(len(k.Env)) * anyBytes
	}
	r.memo.Put(k, r.memo.adopt(e))
}

// keepBelow keeps the entries of the memo below w that the parse keeps entries of (keepEntry),
// before a prune of the memo drops them or moves them into the anchors.
func (p *Parser) keepBelow(w int) {
	t := p.Memo
	if !p.reread.keepsAny() {
		return
	}
	for i, head := range t.Slots[:min(max(w-t.Base, 0), len(t.Slots))] {
		for e := head; e != nil; e = e.Next {
			p.keepEntry(MemoKey{Rule: int(e.Rule), Pos: t.Base + i, Min: int(e.Min), Env: e.EnvKey(), MissingSilent: e.missingSilent}, e)
		}
	}
}

// keepsAny reports whether the parse keeps the entries of any rule.
func (r *rereadUnits) keepsAny() bool { return r != nil && r.keep != nil }

// rereadBytes returns the bytes of what the strict pass keeps for the recovery pass (KeepForReread),
// which the memory count of the parse holds: the units, the table of the entries and their keys.
func (p *Parser) rereadBytes() uint64 {
	r := p.reread
	if r == nil || p.tune.PassMut == PassRereadUncounted {
		return 0
	}
	n := uint64(len(r.bs)) + 4*uint64(len(r.rs)) + r.keyBytes
	if r.memo != nil {
		n = saturatingAdd(n, r.memo.ChargedBytes())
	}
	return n
}

// dropKept releases a part of what the strict pass on p keeps only for the recovery pass when keeping
// it passes the memory limit, the limit of the parse. used is the memory count with what is still kept
// and rise the increase that the check found before any release (BudgetControl.memoryCheck).
//
// The kept strict entries go first (KeepForReread): they are a cache, as a Document's recovery memo is,
// so the parse keeps no entry from then on and its recovery pass runs without them, evaluating the
// calls they would have answered. What no recovery pass can run without goes next, all at once, when
// the parse still passes the limit: the units of a reader parse (KeepForReread) and the checkpoint of a
// commit point (KeepCheckpoints). No later checkpoint is recorded and the strict pass goes on alone; a
// recovery pass would stop for memory before it starts (RecoveryStop). A parse that keeps neither never
// stops so.
//
// Releasing lowers the count; a caller counts again and releases again while the count passes the
// limit. It reports whether it released anything. It is safe on a nil receiver.
func (p *Parser) dropKept(limit, used, rise uint64) bool {
	if p == nil {
		return false
	}
	reread := p.reread != nil && p.tune.PassMut != PassRereadUncounted
	if r := p.reread; reread && r.keep != nil && p.tune.ShareMut != ShareKeptStop {
		r.keep, r.memo, r.keyBytes = nil, nil, 0
		if !r.units {
			p.reread = nil
		}
		return true
	}
	checkpoint := p.ckMode == checkpointRecord && p.checkpointBytes() > 0
	if !reread && !checkpoint {
		return false
	}
	p.reread = nil
	if p.ckMode == checkpointRecord {
		// The mode stays, so that the top call runs the same body to its end, and its records do nothing.
		p.ck = nil
	}
	p.recoveryStop = &runtime.LimitError{Kind: runtime.LimitMemory, Limit: limit, Used: used, Requested: rise,
		Pass: LabelPass(p.tune.PassMut, instrument.PassRecovery)}
	return true
}

// RecoveryStop returns, for a parse whose strict pass dropped what it kept for its recovery pass
// (dropKept), the memory stop of that pass, which a strict pass that fails with a syntax error returns
// in place of its error; it returns nil for any other parse.
func (p *Parser) RecoveryStop() *runtime.LimitError { return p.recoveryStop }

// TakeInput takes the input of p, a parser whose strict pass has ended, for the parser of the
// recovery pass (SetMovedInput): the input that p has decoded or read stays decoded and read, so a
// reader is not read again. The units that the strict pass of a reader parse let go below its floor
// and kept (KeepForReread) join the window again, which then starts where the recovery pass starts to
// read: at the start of the input, or before the commit point that it resumes at. The buffers of the
// input leave p's scratch, which can then be released (ReleaseScratch) and taken by the recovery pass
// without them, and p keeps no input.
func (p *Parser) TakeInput() Input {
	if r := p.reread; r != nil && r.units {
		in := &p.Input
		start, line, col := r.start, r.line, r.col
		if start >= r.end {
			// The window still holds the input from before the commit point.
			start = r.end
			line, col = in.lineCol(start)
		}
		if in.Unit == input.Bytes {
			in.Bs = append(r.bs, in.Bs[r.end-in.Base:]...)
		} else {
			in.In = append(r.rs, in.In[r.end-in.Base:]...)
		}
		in.Base, in.Floor, in.BaseLine, in.BaseCol = start, start, line, col
		in.reread, in.anchored, in.TextFloor = nil, nil, 0
		if !in.keepLines {
			in.streamLines = nil // it may lack the line starts between the new base and the old one
		}
	}
	p.reread = nil // the entries it kept went to the recovery pass (TakeStrictEntries)
	in := p.Input
	if sc := p.Scratch; sc != nil {
		sc.runes, sc.offs, sc.bytes = nil, nil, nil
	}
	p.Input = Input{}
	return in
}

// SetMovedInput makes in, the input that TakeInput took from the parser of a strict pass, the input
// of q, the parser of the recovery pass. The reader's results then report to q (Input.observer), and
// the buffers of the input belong to q, whose scratch keeps them for later parses when it is
// released.
func (q *Parser) SetMovedInput(in Input) {
	q.Input = in
	if o := q.observer; o != nil {
		o.Result = &q.readerResult // the reads of the recovery pass report to q
	}
}

// ReleasePass returns the memory that the counters of c hold for a pass that has ended, before the
// next pass starts on a parser that AttachMemory attaches: the values, errors and memo records that
// the pass built are no longer reachable. What a Document retains (SetRetained) stays counted. It
// changes no compute count: the units of the passes add up. It is safe on a nil receiver.
func (c *BudgetControl) ReleasePass() {
	if c == nil {
		return
	}
	c.memoryCounts = memoryCounts{retained: c.retained}
	c.memP = nil
}

// HoldPassStorage keeps counted under c, across ReleasePass, the storage that the pass that ended on
// p built and that a memo it stored in keeps reachable for the next pass: the keys of its memo
// entries and the recovered error lists that they hold, and the storage of its values, by the chunks
// the pass took, as TakeStrictEntries counts them for the entries it takes. A Document's strict
// memo keeps every entry of its strict pass, and its recovery pass reads them. It is safe on a nil
// c, and does nothing when c does not count the memory of p.
func (c *BudgetControl) HoldPassStorage(p *Parser) {
	if c == nil || c.memP != p {
		return
	}
	held := saturatingAdd(c.memoHeld, p.MemUsed+p.MemKept+uint64(max(p.NodeChunks, 0))*NodeChunk*nodeBytes)
	c.shared = saturatingAdd(c.shared, saturatingAdd(held, c.values))
}

// TakeStrictEntries takes, from p, a parser whose strict pass has ended, the entries of p's memo
// that the recovery pass may read (HandStrictEntries): those of the rules for which reads reports
// true, which are the rules that some rule of the recovery pass reads the strict memo for
// (StrictUses.Reads). Those are adoptable rules, whose entries are sound for the recovery pass
// (spec/proofs/strict-first.md, Lemma 2). The entries are copied into a table of their own, which
// the recovery pass reads and never stores in, so that the storage of every other entry, and of the
// first-call records, goes with p's scratch, which can then be released before the recovery pass
// takes a scratch. The results that the dependency memo keeps in contexts are never in the table:
// they are dropped when their growth ends, and a seed that grows is no result of a call. A pass that
// resumes from the checkpoint of p reads no entry before its commit point (CallTop), so those are not
// taken. A table without entries is not taken either.
//
// The entries of a reader parse that commits include those that the anchors took when the memo was
// pruned past them (Anchor.memo), which are results at the anchors' positions like any other.
//
// The memory of the handed entries stays counted under c: the table by its own count, which
// MemoryUsed reads through the parser of the recovery pass, and the keys of the entries and the
// storage of the strict pass's values, which entries with values keep reachable, in c.shared. The
// values are counted by the chunks that the strict pass took, as a stream counts what its memo
// entries may keep after a commit (memoryCounts.pending): a value keeps its chunk. A table whose
// entries hold no value, as in a recognition, keeps none of them. It is safe on a nil c.
func (p *Parser) TakeStrictEntries(c *BudgetControl, reads func(rule int32) bool) StrictEntries {
	t := p.Memo
	if t == nil || reads == nil || p.tune.ShareMut == ShareOff {
		return StrictEntries{}
	}
	if p.tune.ShareMut == ShareDependent {
		own := &MemoTable{Base: t.Base}
		t.EachAt(func(pos int, e *MemoEntry) {
			if !e.Growing {
				own.Put(MemoKey{Rule: int(e.Rule), Pos: pos, Min: int(e.Min), Env: e.EnvKey(), MissingSilent: e.missingSilent}, own.adopt(e))
			}
		})
		return StrictEntries{table: own, own: true}
	}
	// The entries of the strict pass lie in t and, below its base, in the anchors of a reader
	// parse (Anchor.memo) or, when the strict pass kept them for the recovery pass, all in the
	// table of the re-read (rereadUnits.memo), which holds those of the anchors too: the rules
	// that reads reports are among those it keeps, as both are the adoptable rules of the program
	// of the recovery pass (KeepForReread).
	kept := p.reread != nil && p.reread.memo != nil
	base := t.Base
	switch {
	case kept:
		base = 0
	default:
		for i := range p.Anchors {
			if a := &p.Anchors[i]; a.memo != nil && p.anchorAt(a.Pos) == a {
				base = min(base, a.Pos)
			}
		}
	}
	if p.ck.Count() > 0 {
		base = max(base, p.ck.pos)
	}
	shared := &MemoTable{Base: base}
	dropped := 0
	values := false
	keys := map[*any]struct{}{}
	var keyBytes uint64
	hand := func(pos int, e *MemoEntry) {
		if e.Growing || pos < base || !reads(e.Rule) {
			dropped++
			return
		}
		env := e.EnvKey()
		shared.Put(MemoKey{Rule: int(e.Rule), Pos: pos, Min: int(e.Min), Env: env, MissingSilent: e.missingSilent}, shared.adopt(e))
		values = values || e.Node != nil
		if len(env) > 0 {
			if _, met := keys[&env[0]]; !met {
				keys[&env[0]] = struct{}{}
				keyBytes += uint64(len(env)) * anyBytes
			}
		}
	}
	if kept {
		p.reread.memo.EachAt(hand)
		t.EachAt(hand)
	} else {
		p.eachStrictEntry(hand)
	}
	if p.tune.ShareMut == ShareContextKept {
		// The mutant hands, for each call, the result kept for the first seed that the call read,
		// in place of any entry of the table: a result kept in a context answers every context.
		type call struct{ rule, pos, min int }
		first := map[call]bool{}
		for _, k := range p.keptSeedResults {
			at := call{k.key.Rule, k.key.Pos, k.key.Min}
			if reads(int32(k.key.Rule)) && !first[at] {
				first[at] = true
				e := shared.adopt(k.e)
				e.setPresent(shared, ^uint32(0))
				shared.Put(k.key, e)
			}
		}
	}
	if st := p.tune.Handoff; st != nil {
		st.Handed, st.Dropped = shared.Len(), dropped
	}
	if shared.Len() == 0 {
		return StrictEntries{}
	}
	if c == nil || c.memP != p {
		return StrictEntries{table: shared, uses: StrictUsesOf(p.tune.ShareMut)}
	}
	c.shared = saturatingAdd(c.shared, keyBytes)
	if values {
		p.shareValues(c, p.strictValueBytes(c))
	}
	return StrictEntries{table: shared, uses: StrictUsesOf(p.tune.ShareMut)}
}

// strictValueBytes returns the storage of the values of the strict pass on p, under c: the chunks that
// the pass took, the values that c counted itself and, in a stream, those of both that its commits let
// go of while a memo entry could still hold them (memoryCounts.pending).
func (p *Parser) strictValueBytes(c *BudgetControl) uint64 {
	return p.MemUsed + p.MemKept + uint64(max(p.NodeChunks, 0))*NodeChunk*nodeBytes + c.values + c.pending
}

// shareValues keeps n bytes of the storage of the values of the strict pass on p counted under c until
// the parse ends, as what the recovery pass takes from the strict pass holds one of them. The strict
// entries (TakeStrictEntries) and the checkpoint (TakeCheckpoint) share that storage, so it is counted
// once: the larger of the two amounts.
func (p *Parser) shareValues(c *BudgetControl, n uint64) {
	if n <= c.sharedValues {
		return
	}
	c.shared = saturatingAdd(c.shared-c.sharedValues, n)
	c.sharedValues = n
}

// StrictEntries are the entries of a strict pass that TakeStrictEntries took for the recovery pass,
// with the uses that the recovery pass makes of them. own marks those of the mutant ShareDependent,
// which the recovery pass takes into its own memo.
type StrictEntries struct {
	table *MemoTable
	uses  StrictUses
	own   bool
}

// HandStrictEntries gives q, the parser of the recovery pass, the entries s of the strict pass before
// it (TakeStrictEntries), which it reads (q.StrictMemo) and never stores in.
func (q *Parser) HandStrictEntries(s StrictEntries) {
	if s.table == nil {
		return
	}
	if !s.own {
		q.ReadStrict(s.table, s.uses)
		return
	}
	s.table.EachAt(func(pos int, e *MemoEntry) {
		q.Memo.Put(MemoKey{Rule: int(e.Rule), Pos: pos, Min: int(e.Min), Env: e.EnvKey(), MissingSilent: e.missingSilent}, q.Memo.adopt(e))
	})
}

// eachStrictEntry passes every entry of the strict pass that ended on p to f with its position: those
// that the anchors of a reader parse hold (Anchor.memo, the first anchor at each position), then
// those of the memo table.
func (p *Parser) eachStrictEntry(f func(pos int, e *MemoEntry)) {
	for i := range p.Anchors {
		a := &p.Anchors[i]
		if p.anchorAt(a.Pos) != a {
			continue
		}
		for e := a.memo; e != nil; e = e.Next {
			f(a.Pos, e)
		}
	}
	p.Memo.EachAt(f)
}

// adopt returns an entry of t with the result of e, an entry of another table, with records of
// its own from t: its value, outcome, positions, expectations, present set and recovered errors.
// Its key is set by the store (Put).
func (t *MemoTable) adopt(e *MemoEntry) *MemoEntry {
	v := *e
	v.Next, v.x, v.exp, v.present, v.form = nil, nil, 0, 0, 0
	n := t.Alloc()
	n.reset(v)
	n.setVgen(t, e.Vgen())
	n.SetExps(t, e.Exps())
	n.setPresent(t, e.Present())
	n.SetRecs(t, e.Recs())
	return n
}
