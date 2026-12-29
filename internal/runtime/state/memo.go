package state

import (
	"slices"
	"unsafe"
)

// MemoTable is the memo table ((rule, position, binding level) → result). It keeps a linked
// list of entries per position. Positions are offsets from the start of the input; entries at
// positions before base have been discarded (stream parsing). Compared with a Go map, it avoids
// the cost of hashing entries and growing the table, and it can be pruned in position order.
type MemoTable struct {
	Base  int
	Slots []*MemoEntry // list of entries at position base+i (memoGap.slot)
	slab  []MemoEntry  // area for allocating entries in bulk
	// Chunks are the areas slab came from, kept by reset for later parses; used counts those in use.
	Chunks [][]MemoEntry
	used   int
	// Free links retired entries through next. Retiring clears their result
	// references; reuse bounds slab growth in streams and edited Documents.
	Free *MemoEntry
	// exts and rares are the chunks of the entries' records (MemoEntry.x), which a retired entry
	// keeps for its reuse.
	exts  memoSideSlab[memoExt]
	rares memoSideSlab[memoRare]
	// seeds holds the insertions of the seeds of left recursion in the missing-token mode, by entry
	// (Parser.RecordMissingSeed), apart from the entries, so that no ordinary entry carries a slice
	// for them. Retire drops the record of the entry it retires: the entry is reused for other
	// results, which must not replay the insertions of the seed that it was.
	seeds map[*MemoEntry][]MissingTokenEvent
	// seedBytes counts the bytes of the insertions that seeds holds, for the memory limit: a record
	// that is dropped or replaced no longer counts.
	seedBytes uint64
	// Document edits splice positions in and out at the gap (in Document tables, where base is 0):
	// moving it costs only the distance to the next edit.
	memoGap
	// memoWhere is the form of the slots: kept by entry while the table stores only at marked starts.
	memoWhere
	// firstCalls records the calls whose memoization a whole-input parse defers (seen.first).
	firstCalls
	// MemBytes counts the bytes of the slots the table has taken into use (budget_memory.go,
	// ChargedBytes). Reset clears it.
	MemBytes uint64
	// Index holds the hash index of each position whose chain has more entries
	// than a lookup walks (memoScan), by position. Splice and the end of a Document parse drop all of them (DropIndexes).
	Index map[int]memoIndex[MemoEntry]
	// IndexBytes counts the bytes of the indexes in Index, for the memory limit (ChargedBytes).
	IndexBytes uint64
	// assignments counts the assignments of string variables that the Document parses of the table
	// made (assign); Reset, which drops every entry, clears it.
	assignments uint64
	// strings numbers from 1 the strings that the Document parses of the table bound to the variables
	// that threshold rules read, and the initial values of those variables that their keys held
	// (intern), and stringBytes counts its bytes for the memory limit (ChargedBytes). The table grows
	// by one entry for each distinct string, and Reset, which drops every entry, drops it.
	strings     map[string]uint64
	stringBytes uint64
}

// internEntryBytes is the count of an entry of the table of interned strings without the bytes of
// its string: the header of the string and its number.
const internEntryBytes = 24

// intern returns the number of s in the table of interned strings, which it adds s to if it is new.
func (t *MemoTable) intern(s string) uint64 {
	if id, ok := t.strings[s]; ok {
		return id
	}
	if t.strings == nil {
		t.strings = map[string]uint64{}
	}
	id := uint64(len(t.strings)) + 1
	t.strings[s] = id
	t.stringBytes += internEntryBytes + uint64(len(s))
	return id
}

// assign returns the stamp of an assignment of a string variable in a Document parse: one that no other
// assignment that an entry of the table may hold in its key has.
func (t *MemoTable) assign() uint64 {
	t.assignments++
	return t.assignments
}

// Assignments returns the number of assignments that the parses of the table stamped (Parser.Reach).
func (t *MemoTable) Assignments() uint64 { return t.assignments }

// DropIndexes drops the hash indexes of the table: a Document parse that ends drops its own, so that the
// index of a position tells that this parse removed the stale entries of the chain (memoChainIndex), and a
// Document holds none between parses.
func (t *MemoTable) DropIndexes() { t.Index, t.IndexBytes = nil, 0 }

// sparseMemo enables the sparse first-call record (firstCalls.sparse); the reference build
// sxir_reference_sparse_memo disables it.
const sparseMemo = SparseMemo

func NewMemoTable() *MemoTable { return &MemoTable{} }

// slotOf returns the index of the slot of the position at the offset i from the base, or -1 if the table
// has none (memoWhere).
func (t *MemoTable) slotOf(i int) int {
	if s := t.slot(i); s < len(t.Slots) {
		return s
	}
	return t.entrySlot(i)
}

// place returns the index of the slot of a store of the parse p at the position pos, the offset i
// from the base. In a table that is kept by entry or has no slots, a store at a marked start is that
// of a threshold entry: a table without slots becomes one kept by entry, and the position takes its
// slot there, a new one if it has none. A store at another position makes a table kept by entry
// dense (memoWhere).
//
// Only a store asks for which the table has no slot by position and is kept by entry or has no slots
// (memoWhere.places).
func (t *MemoTable) place(p *Parser, pos, i int) int {
	if p != nil && p.thrMarked(pos) {
		if s := p.tune.Stats; s != nil && !t.byEntry {
			s.MemoByEntry.Add(1)
		}
		t.byEntry, t.memoGap = true, memoGap{gapLen: pastSlots}
		k, added := t.memoWhere.place(i, len(t.Slots))
		if added {
			t.MemBytes += whereBytes
		}
		return k
	}
	if t.byEntry {
		if s := p.tune.Stats; s != nil {
			s.MemoTurnedDense.Add(1)
		}
		t.MemBytes -= min(t.MemBytes, uint64(len(t.Slots))*memoSlotBytes+uint64(len(t.where))*whereBytes)
		t.Slots, _ = densify(&t.memoWhere, t.Slots, p.memoPositions())
		t.memoGap = memoGap{}
		t.MemBytes += uint64(len(t.Slots)) * memoSlotBytes
	}
	return t.slot(i)
}

// Get returns the entry for key k.
func (t *MemoTable) Get(k MemoKey) (*MemoEntry, bool) {
	i := t.slot(k.Pos - t.Base)
	if i < 0 || i >= len(t.Slots) {
		if i = t.entrySlot(k.Pos - t.Base); i < 0 {
			return nil, false
		}
	}
	e, n := t.Slots[i], 0
	for ; e != nil && n < memoScan; e, n = e.Next, n+1 {
		if e.Rule == int32(k.Rule) && e.Min == int32(k.Min) && e.missingSilent == k.MissingSilent && slices.Equal(e.EnvKey(), k.Env) {
			return e, true
		}
	}
	if e == nil {
		return nil, false
	}
	ix := t.indexAt(k.Pos, t.Slots[i])
	h, _ := memoKeyHash(int32(k.Rule), int32(k.Min), k.MissingSilent, k.Env)
	_, x := ix.probe(h, func(x *MemoEntry) bool {
		return x.Rule == int32(k.Rule) && x.Min == int32(k.Min) && x.missingSilent == k.MissingSilent && slices.Equal(x.EnvKey(), k.Env)
	})
	return x, x != nil
}

// joinStored returns the entry that a store of e keeps under the key of x, the entry stored there:
// the join of the two, which answers every call that either answers (CallBegin). A store never
// narrows the calls that a current entry answers (see "Evaluations of Rules" in
// spec/runtime/parsing.md). x stays if it was computed outside a lookahead and e inside one;
// otherwise e replaces it and takes its present set, to which the caller adds that of e's context
// (CallEnd). Both read no growing result, so each is the result of the call outside every context:
// neither makes a call at the position that a growth of either present set would answer, and the
// result holds in every context whose growths are in their union. An entry that a lookup would not return, one that lags
// behind an edit it cannot be advanced past (AdvanceEntry), is not current: e replaces it as before.
func (p *Parser) joinStored(x, e *MemoEntry) *MemoEntry {
	if x == e || x.Vgen() != p.Gen && !AdvanceEntry(x.withExt(p.Memo), p.Edits[:p.Gen]) {
		return e
	}
	if !x.silent && e.silent {
		return x
	}
	e.setPresent(p.Memo, x.Present())
	return e
}

// grow returns slots, the slots of t, grown to hold slot i, and charges the slots it adds (MemBytes).
// The slots are charged by their length, not their capacity, so the count does not depend on the
// capacity an earlier parse left. The capacity doubles, but not past positions, the slots of the
// whole input when the parse has it (memoPositions), which no slot of the parse passes. It does not
// start there: a parse that memoizes only near the start of a long input would hold a slot for every
// position of it.
func (t *MemoTable) grow(slots []*MemoEntry, i, positions int) []*MemoEntry {
	n := i + 1
	t.MemBytes += uint64(n-len(slots)) * memoSlotBytes
	if n <= cap(slots) {
		return slots[:n]
	}
	c := max(2*cap(slots), n, 64)
	if positions > 0 {
		c = min(c, max(positions, n))
	}
	grown := make([]*MemoEntry, n, c)
	copy(grown, slots)
	return grown
}

// memoPositions returns the slots of the memo table of p for the whole input, one for each position of
// the input and one for its end, when the parse has the whole input; 0 for a table that p does not
// store into, a stream and a reader parse.
func (p *Parser) memoPositions() int {
	if p == nil || p.Reader != nil || p.Stream || p.Memo.Base != 0 {
		return 0
	}
	return p.Loaded() + 1
}

// Put sets the entry for key k to e, replacing any existing entry for the same key.
func (t *MemoTable) Put(k MemoKey, e *MemoEntry) {
	t.put(k, e, nil)
}

// put sets the entry for key k to e, replacing any existing entry for the same key unless p, if
// not nil, keeps that entry (Parser.joinStored), and returns the entry it keeps.
func (t *MemoTable) put(k MemoKey, e *MemoEntry, p *Parser) *MemoEntry {
	i := k.Pos - t.Base
	if i < 0 {
		return e // discarded position
	}
	at := i
	if i = t.slot(i); i >= len(t.Slots) {
		if t.places(len(t.Slots)) {
			i = t.place(p, k.Pos, at)
		}
		if i >= len(t.Slots) {
			t.Slots = t.grow(t.Slots, i, p.memoPositions())
		}
	}
	link := &t.Slots[i]
	same := func(x *MemoEntry) bool {
		return x.Rule == int32(k.Rule) && x.Min == int32(k.Min) && x.missingSilent == k.MissingSilent && slices.Equal(x.EnvKey(), k.Env)
	}
	for n := 0; *link != nil && n < memoScan; link, n = &(*link).Next, n+1 {
		if x := *link; same(x) {
			if p != nil && p.joinStored(x, e) == x {
				return x
			}
			setKey(e, k)
			t.reindex(k.Pos, x, e)
			e.Next = x.Next
			*link = e
			if x != e {
				// A replaced growth seed is no longer GrowState.best: the
				// caller installs its new best before replacing the key.
				t.Retire(x)
			}
			return e
		}
	}
	if *link != nil {
		// A long chain: the index finds the entry to replace, and a walk finds its link.
		ix := t.indexAt(k.Pos, t.Slots[i])
		h, _ := memoKeyHash(int32(k.Rule), int32(k.Min), k.MissingSilent, k.Env)
		slot, x := ix.probe(h, same)
		if x != nil && p != nil && p.joinStored(x, e) == x {
			return x
		}
		setKey(e, k)
		ix[slot] = e
		if x == nil {
			t.IndexBytes += memoIndexEntryBytes
		}
		if x != nil {
			link = &t.Slots[i]
			for *link != x {
				link = &(*link).Next
			}
			e.Next = x.Next
			*link = e
			if x != e {
				t.Retire(x)
			}
			return e
		}
	}
	setKey(e, k)
	e.Next = t.Slots[i]
	t.Slots[i] = e
	return e
}

// setKey records the key k in the entry e.
func setKey(e *MemoEntry, k MemoKey) {
	e.Rule, e.Min = int32(k.Rule), int32(k.Min)
	e.SetEnvKey(k.Env)
	e.missingSilent = k.MissingSilent
}

// Len returns the number of entries.
func (t *MemoTable) Len() int {
	n := 0
	t.Each(func(*MemoEntry) { n++ })
	return n
}

// memoChunkLog is the log2 of the number of entries of the largest chunk of the memo table.
const memoChunkLog = 10

// memoChunkMax is the number of entries of the largest chunk of the memo table.
const memoChunkMax = 1 << memoChunkLog

// memoChunkBytes[i] is the number of bytes that the allocator takes for chunk i of the memo table,
// which has memoChunkEntriesAt(i) entries of memoBytes each: the allocator's size class for the
// request (up to 32 KiB) or the whole pages of it (above), so that the bytes charged for a chunk are
// the bytes the allocator takes. Chunks past the table have memoChunkMax entries, 9 pages for
// 72-byte entries. TestMemoChunkIsAllocatedExactly measures each size and fails if one changes.
var memoChunkBytes = [...]uint64{80, 144, 288, 640, 1280, 2688, 4864, 9472, 19072, 40960, 73728}

// memoExtChunkBytes and memoRareChunkBytes are the bytes that the allocator takes for chunk i of the
// records of edits and of the rare parts of the entries (24 bytes each), which have
// memoChunkEntriesAt(i) records, as memoChunkBytes is for the entries.
var (
	memoExtChunkBytes  = [len(memoChunkBytes)]uint64{24, 48, 96, 192, 384, 896, 1792, 3200, 6528, 13568, 27264}
	memoRareChunkBytes = [len(memoChunkBytes)]uint64{24, 48, 96, 192, 384, 896, 1792, 3200, 6528, 13568, 27264}
)

// memoChunkPrefix[n] is the sum of memoChunkBytes over the first n chunks.
var memoChunkPrefix = func() (p [len(memoChunkBytes) + 1]uint64) {
	for i, b := range memoChunkBytes {
		p[i+1] = p[i] + b
	}
	return p
}()

// memoChunkEntriesAt returns the number of entries of chunk i of the memo table. The chunks double
// from one entry up to memoChunkMax, so that a small parse takes a small chunk, and the chunks of a
// large one are whole pages.
func memoChunkEntriesAt(i int) int {
	return 1 << min(i, memoChunkLog)
}

// memoChunkBytesAt returns the bytes the allocator takes for chunk i (memoChunkBytes).
func memoChunkBytesAt(i int) uint64 {
	return memoChunkBytes[min(i, len(memoChunkBytes)-1)]
}

// memoChunksCharged returns the bytes of the first n chunks of the memo table.
func memoChunksCharged(n int) uint64 {
	last := len(memoChunkBytes)
	if n <= last {
		return memoChunkPrefix[n]
	}
	return memoChunkPrefix[last] + uint64(n-last)*memoChunkBytes[last-1]
}

// Alloc returns a new entry.
func (t *MemoTable) Alloc() *MemoEntry {
	if e := t.Free; e != nil {
		t.Free = e.Next
		e.Next = nil
		return e
	}
	if len(t.slab) == 0 {
		if t.used == len(t.Chunks) {
			t.Chunks = append(t.Chunks, make([]MemoEntry, 1<<min(t.used, memoChunkLog)))
		}
		t.slab = t.Chunks[t.used]
		t.used++
	}
	e := &t.slab[0]
	t.slab = t.slab[1:]
	return e
}

// ChargedBytes returns the memory count of the table: the chunks in use, whether kept from an
// earlier parse or new, so that the count does not depend on what an earlier parse left, the slots
// it has taken (MemBytes), the record of first calls, and the hash indexes of long chains
// (IndexBytes). The chunks are counted from the state that Alloc already keeps, so that it stays
// inlinable.
func (t *MemoTable) ChargedBytes() uint64 {
	return t.MemBytes + t.firstCalls.chargedBytes() + t.IndexBytes + t.stringBytes + memoChunksCharged(t.used) + t.exts.bytes + t.rares.bytes
}

// Retire releases all result references and makes an unlinked entry reusable.
// It must not be called on a seed still held by an active GrowState.
func (t *MemoTable) Retire(e *MemoEntry) {
	e.clear()
	t.dropSeed(e)
	e.Next = t.Free
	t.Free = e
}

// Reset empties the table for another parse, keeping of its storage what fits the budget b: the
// slots and the leading entry chunks after their directory, cleared only where the parse used them, and the record of first
// calls within what remains (firstCalls.reset). What does not fit is dropped uncleared.
func (t *MemoTable) Reset(b *KeepBudget) {
	slots := t.Slots
	if b.keep(uint64(cap(slots)) * ptrBytes) {
		clear(slots) // the positions this parse reached; the rest is clear already
		slots = slots[:0]
	} else {
		slots = nil
	}
	var chunks [][]MemoEntry
	if b.keep(uint64(cap(t.Chunks)) * uint64(unsafe.Sizeof(chunks))) {
		k := 0
		for k < len(t.Chunks) && b.keep(memoChunkBytesAt(k)) {
			k++
		}
		for _, c := range t.Chunks[:min(k, t.used)] {
			clear(c) // the chunks past used were cleared when an earlier parse released them
		}
		clear(t.Chunks[k:])
		chunks = t.Chunks[:k]
	}
	t.firstCalls.reset(b)
	*t = MemoTable{Slots: slots, Chunks: chunks, firstCalls: t.firstCalls}
}

// Prune discards the entries at positions before pos.
func (t *MemoTable) Prune(pos int) {
	k := pos - t.Base
	if k <= 0 {
		return
	}
	drop := func(head *MemoEntry) {
		for e := head; e != nil; {
			next := e.Next
			// The start rule may still be growing across a commit. Its
			// stack-owned best must survive even after its slot is gone.
			if !e.Growing {
				t.Retire(e)
			}
			e = next
		}
	}
	if t.byEntry {
		// A table kept by entry returns the slots and the map entries of the pruned positions, and
		// keeps the others in their order (pruneSparse).
		t.MemBytes -= min(t.MemBytes, uint64(len(t.Slots))*memoSlotBytes+uint64(len(t.where))*whereBytes)
		t.Slots, _ = pruneSparse(&t.memoWhere, t.Slots, k, drop)
		t.MemBytes += uint64(len(t.Slots))*memoSlotBytes + uint64(len(t.where))*whereBytes
		k = 0
	}
	for _, head := range t.Slots[:min(k, len(t.Slots))] {
		drop(head)
	}
	t.MemBytes -= min(t.MemBytes, uint64(min(k, len(t.Slots)))*memoSlotBytes)
	if k == 0 {
		// The slots are those of the positions that stay.
	} else if k >= len(t.Slots) {
		clear(t.Slots)
		t.Slots = t.Slots[:0]
	} else {
		// Compact the remaining part to the front so no references to discarded entries remain.
		n := copy(t.Slots, t.Slots[k:])
		clear(t.Slots[n:])
		t.Slots = t.Slots[:n]
	}
	for p := range t.Index {
		if p < pos {
			t.dropIndex(p)
		}
	}
	t.Base = pos
}

// Splice adjusts the table to the last of the Document edits, which replaced the positions
// [start, end) with delta more positions. Entries elsewhere move with their positions, and the edits
// are applied to them when they are next looked up (AdvanceEntry); the entries at the positions
// [start, end] are decided now: each that is still valid after the edits stays, at its position if
// it examined only input before the edit, and moved by delta if it examined only input after it.
// The edits before the last are applied first, so that the entry's examined end is in the positions
// that the last edit names; an entry that lags behind more than PendingEditLimit edits is invalid,
// as it is when AdvanceEntry applies all of them at once. Only tables without pruning (base 0) are
// spliced.
func (t *MemoTable) Splice(edits []DocEdit) {
	ed := edits[len(edits)-1]
	t.DropIndexes() // entries move to other positions
	// Detach the entries at [start, end] and keep the valid ones with their new positions.
	type kept struct {
		e   *MemoEntry
		pos int
	}
	var stay []kept
	for pos := ed.Start; pos <= ed.End; pos++ {
		i := t.slot(pos)
		if i >= len(t.Slots) {
			break
		}
		for e := t.Slots[i]; e != nil; {
			next := e.Next
			if len(edits)-int(e.Vgen()) <= PendingEditLimit && AdvanceEntry(e.withExt(t), edits[:len(edits)-1]) {
				to := pos
				if int(e.Examined) > ed.Start {
					to += ed.Delta
				}
				if AdvanceEntry(e, edits) {
					stay = append(stay, kept{e, to})
					e = next
					continue
				}
			}
			t.Retire(e)
			e = next
		}
		t.Slots[i] = nil
	}
	var added int
	t.Slots, added = moveGap(&t.memoGap, t.Slots, ed.Start, ed.End, ed.Delta)
	t.MemBytes += uint64(added) * memoSlotBytes
	for _, k := range stay {
		i := t.slot(k.pos)
		k.e.Next = t.Slots[i]
		t.Slots[i] = k.e
	}
}

// EachAt passes every entry and its position to f in position order. The position of an entry is
// that of its slot: an entry keeps none of its own.
func (t *MemoTable) EachAt(f func(pos int, e *MemoEntry)) {
	if t.byEntry {
		order, at := t.inOrder(len(t.Slots))
		for _, i := range order {
			for e := t.Slots[i]; e != nil; {
				next := e.Next
				f(t.Base+int(at[i]), e)
				e = next
			}
		}
		return
	}
	for i, head := range t.Slots {
		pos := i
		if i >= t.gap+t.gapLen {
			pos -= t.gapLen
		}
		for e := head; e != nil; {
			next := e.Next
			f(t.Base+pos, e)
			e = next
		}
	}
}

// Each passes every entry to f in position order.
func (t *MemoTable) Each(f func(e *MemoEntry)) {
	if t.byEntry {
		t.EachAt(func(_ int, e *MemoEntry) { f(e) })
		return
	}
	for _, head := range t.Slots {
		for e := head; e != nil; {
			next := e.Next
			f(e)
			e = next
		}
	}
}

// dropSeed drops the insertions recorded for the seed e (Parser.RecordMissingSeed), if any, and
// their bytes from the count.
func (t *MemoTable) dropSeed(e *MemoEntry) {
	if events, ok := t.seeds[e]; ok {
		t.seedBytes -= seedEventsBytes(events)
		delete(t.seeds, e)
	}
}

// DropMissingSeeds drops the insertions of every seed, at the end of a parse whose table outlives it
// (a Document's): they are that parse's, and no later parse replays them or keeps them in the bytes
// that it retains.
func (t *MemoTable) DropMissingSeeds() { t.seeds, t.seedBytes = nil, 0 }

// seedEventsBytes is the bytes that the insertions events of a seed count.
func seedEventsBytes(events []MissingTokenEvent) uint64 {
	return uint64(cap(events)) * uint64(unsafe.Sizeof(MissingTokenEvent{}))
}
