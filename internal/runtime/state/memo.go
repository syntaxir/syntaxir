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
	Slots []*MemoEntry // list of entries at position base+i (at)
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
	// Doc holds the slots instead of Slots in the table of a Document, whose edits move them (Splice)
	// and whose Base is 0 (NewDocumentMemo).
	Doc *docSlots[*MemoEntry]
	// firstCalls records the calls whose memoization a whole-input parse defers (seen.first).
	firstCalls
	// MemBytes counts the bytes of Slots that the table has taken into use (budget_memory.go,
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

// NewDocumentMemo returns an empty table for the parses of a Document, which its edits splice.
func NewDocumentMemo() *MemoTable { return &MemoTable{Doc: &docSlots[*MemoEntry]{}} }

// at returns the slot of the position at the distance i from Base, or nil if the table has none there. The caller stores no entry
// through it (need). A parse goes on near its last position, so in a Document the slot is mostly in the plain
// chunk found last: at finds it there with one comparison, without a call.
func (t *MemoTable) at(i int) **MemoEntry {
	if d := t.Doc; d != nil {
		if j := i - d.lo; uint(j) < uint(len(d.cur)) {
			return &d.cur[j]
		}
	}
	return t.find(i)
}

// find is at for a position outside the plain chunk found last, and for a table without chunks.
func (t *MemoTable) find(i int) **MemoEntry {
	if uint(i) < uint(len(t.Slots)) {
		return &t.Slots[i]
	}
	if t.Doc == nil {
		return nil
	}
	return t.Doc.find(i)
}

// held is need for a position in the plain chunk found last, and nil for any other.
func (t *MemoTable) held(i int) **MemoEntry {
	d := t.Doc
	if d == nil {
		return nil
	}
	j := i - d.lo
	if uint(j) >= uint(len(d.cur)) {
		return nil
	}
	if w := j >> 6; d.cur[j] == nil && uint(w) < uint(len(d.marks)) {
		d.marks[w].mask |= 1 << (j & 63)
	}
	return &d.cur[j]
}

// need returns the slot of the position at the distance i from Base, i >= 0, for a store, growing the
// table to hold it, up to positions (grow).
func (t *MemoTable) need(i, positions int) **MemoEntry {
	if t.Doc != nil {
		return t.Doc.need(i, positions)
	}
	if uint(i) < uint(len(t.Slots)) {
		return &t.Slots[i]
	}
	t.Slots = t.grow(t.Slots, i, positions)
	return &t.Slots[i]
}

// dropSlot lets go of the slot of the position at the distance i from Base, whose chain a lookup has
// emptied, in the table of a Document, which holds no slot for most positions without entries.
func (t *MemoTable) dropSlot(i int) {
	if t.Doc != nil {
		t.Doc.drop(i)
	}
}

// CloseSlots ends the stores of a parse of a Document: its slots take the form that they keep until the next.
func (t *MemoTable) CloseSlots() { t.Doc.close() }

// Empty reports whether no store has reached the table since it was made: it has no slots.
func (t *MemoTable) Empty() bool { return len(t.Slots) == 0 && (t.Doc == nil || t.Doc.n == 0) }

// Get returns the entry for key k.
func (t *MemoTable) Get(k MemoKey) (*MemoEntry, bool) {
	head := t.at(k.Pos - t.Base)
	if head == nil {
		return nil, false
	}
	e, n := *head, 0
	for ; e != nil && n < memoScan; e, n = e.Next, n+1 {
		if e.Rule == int32(k.Rule) && e.Min == int32(k.Min) && e.missingSilent == k.MissingSilent && slices.Equal(e.EnvKey(), k.Env) {
			return e, true
		}
	}
	if e == nil {
		return nil, false
	}
	ix := t.indexAt(k.Pos, *head)
	h := keyHash(int32(k.Rule), int32(k.Min), k.MissingSilent, k.Env)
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
	head := t.need(i, p.memoPositions())
	link := head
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
		ix := t.indexAt(k.Pos, *head)
		h := keyHash(int32(k.Rule), int32(k.Min), k.MissingSilent, k.Env)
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
			link = head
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
	e.Next = *head
	*head = e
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
// it has taken (MemBytes, Doc), the record of first calls, and the hash indexes of long chains
// (IndexBytes). The chunks are counted from the state that Alloc already keeps, so that it stays
// inlinable.
func (t *MemoTable) ChargedBytes() uint64 {
	return t.MemBytes + t.Doc.bytes() + t.firstCalls.chargedBytes() + t.IndexBytes + memoChunksCharged(t.used) + t.exts.bytes + t.rares.bytes
}

// SlotStorage returns the bytes of the slots that the table holds, by capacity, and in a Document those of the
// descriptors of the chunks in use.
func (t *MemoTable) SlotStorage() uint64 { return uint64(cap(t.Slots))*memoSlotBytes + t.Doc.bytes() }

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
	for _, head := range t.Slots[:min(k, len(t.Slots))] {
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
	t.MemBytes -= min(t.MemBytes, uint64(min(k, len(t.Slots)))*memoSlotBytes)
	if k >= len(t.Slots) {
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
// it examined only input before the edit, and moved by delta if it examined only input after it. A
// deletion brings the two to one position, where one entry of each key stays (joinCopies).
// The edits before the last are applied first, so that the entry's examined end is in the positions
// that the last edit names; an entry that lags behind more than PendingEditLimit edits is invalid,
// as it is when AdvanceEntry applies all of them at once. Only the tables of Documents
// (NewDocumentMemo) are spliced.
func (t *MemoTable) Splice(edits []DocEdit) {
	ed := edits[len(edits)-1]
	t.DropIndexes() // entries move to other positions
	// Detach the entries at [start, end]: the valid ones stay at the start or follow the replaced input.
	var stay, moved []*MemoEntry
	t.Doc.take(ed.Start, ed.End, func(_ int, e *MemoEntry) {
		for e != nil {
			next := e.Next
			if len(edits)-int(e.Vgen()) <= PendingEditLimit && AdvanceEntry(e.withExt(t), edits[:len(edits)-1]) {
				to := &stay
				if int(e.Examined) > ed.Start {
					to = &moved
				}
				if AdvanceEntry(e, edits) {
					*to = append(*to, e)
					e = next
					continue
				}
			}
			t.Retire(e)
			e = next
		}
	})
	if ed.Start < ed.End && ed.End+ed.Delta == ed.Start {
		t.joinCopies(stay, moved)
	}
	t.Doc.edit(ed.Start, ed.End, ed.Delta)
	link := func(pos int, entries []*MemoEntry) {
		for _, e := range entries {
			if e != nil {
				head := t.Doc.need(pos, 0)
				e.Next = *head
				*head = e
			}
		}
	}
	link(ed.Start, stay)
	link(ed.End+ed.Delta, moved)
}

// joinCopies leaves one of each two entries of one key that a deletion brings to one position, one of
// stay, from before the deleted input, and one of moved, from after it, and sets the element of the other
// to nil (memo.splice). Neither examined any input, so both hold the same result, which no growth in
// progress is part of, and the one that stays answers every call that either answers: the one that was
// computed outside a lookahead if only one was, and otherwise the one of moved, with the union of the
// present sets, as when a store joins with the entry of its key (Parser.joinStored).
func (t *MemoTable) joinCopies(stay, moved []*MemoEntry) {
	same := func(x, y *MemoEntry) bool {
		return x.Rule == y.Rule && x.Min == y.Min && x.missingSilent == y.missingSilent && memoKeyIdentical(x.EnvKey(), y.EnvKey())
	}
	joinPairs(stay, moved, t.entryHash, same, func(i, j int) {
		keep, drop := moved[j], &stay[i]
		if keep.silent && !(*drop).silent {
			keep, drop = stay[i], &moved[j]
		}
		keep.setPresent(t, keep.Present()|(*drop).Present())
		t.Retire(*drop)
		*drop = nil
	})
}

// EachAt passes every entry and its position to f in position order. The position of an entry is
// that of its slot: an entry keeps none of its own.
func (t *MemoTable) EachAt(f func(pos int, e *MemoEntry)) {
	eachSlot(t.Slots, t.Doc, func(pos int, e *MemoEntry) {
		for e != nil {
			next := e.Next
			f(t.Base+pos, e)
			e = next
		}
	})
}

// Each passes every entry to f in position order.
func (t *MemoTable) Each(f func(e *MemoEntry)) {
	t.EachAt(func(_ int, e *MemoEntry) { f(e) })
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
