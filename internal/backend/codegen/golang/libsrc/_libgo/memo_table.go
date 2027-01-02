package libgo

import (
	"fmt"
	"math"
	"unsafe"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// memoTable is the memo of a parse, and of a Document between its parses: the results of rule calls
// by position, rule, binding level and the values of the rule's variables. The Node library, the typed
// library and the engine use it with the type V of their values.
//
// A Document keeps an entry for most calls of its text, several times as many as the nodes of its
// tree, so an entry holds only what its result needs:
//
//   - every entry has a cell of 16 bytes (memoCell), which holds no pointer;
//   - the value of an entry that has one stands at the place of its cell (memoCells);
//   - an entry that the cell cannot hold has an extension (memoExt) of 48 bytes, and behind it a rare
//     part (memoRare) for what few entries keep.
//
// A cell keeps the end, the examined end and the farthest failure as distances from the position of
// its slot, so an edit that moves the entry changes none of them.
type memoTable[V comparable] struct {
	// slots holds the first entry of the chain of each position from base on, as a link (memoCell.key).
	slots []uint64
	// front holds the empty slots of the same array before those of slots, which the prunes of a stream left
	// there (prune). Its capacity is the whole array.
	front []uint64
	// base is the position of the first slot: the floor of a stream's memo (prune), below which lookups
	// find nothing and stores keep nothing, and 0 otherwise.
	base int
	// doc holds the slots instead of slots in the table of a Document, whose edits move them (splice).
	doc   *docSlots[uint64]
	cells memoCells[V]
	exts  memoSlab[memoExt]
	rares memoSlab[memoRare]
	// free links the retired cells through their keys: those of entries without a value, and those of entries with one.
	free [2]memoRef
	// freeExt links the extensions that no entry uses through memoExt.envN.
	freeExt memoRef
	// index holds the hash index of each position whose chain is longer than a lookup walks (memoScan).
	// An index belongs to one parse (dropIndexes) and holds no stale entry (indexed).
	index map[int]memoIndex[memoRef]
	// indexBytes counts the bytes of index, for the memory limit (tableBytes).
	indexBytes uint64
	// indexRoom is the largest number of indexes that index had at a prune since it was made (roomAtPrune).
	indexRoom int
	// slotBytes counts the bytes of slots that the table has taken into use (tableBytes).
	slotBytes uint64
	// reach is the number of assignments that the Document had stamped when the parse started, 0 outside
	// a Document and in its first parse: an entry whose key holds one of them is out of reach (outOfReach).
	reach uint64
	// holds are the holdings of the parse, which count the errors and keys that the entries hold, nil unless a
	// prune under a memory limit made them.
	holds *holdings
	// one holds the expectation that memoHit.exps returns for an entry that keeps one in place.
	one [1]ExpID
}

// memoRef names a record of a memoSlab; 0 names none.
type memoRef uint64

// memoRefBits is the width of a reference in a cell and in a link: 2^35 cells take 512 GiB.
const memoRefBits = 35

const memoRefMask = 1<<memoRefBits - 1

// memoCell is what every entry keeps, in 16 bytes. Its fields, from the low bits up:
//
//	key:  the next entry of the chain (35), and the packed key (29, memoKey.packed)
//	data: 40 bits that an entry without an extension uses for the expectations and the present set (16, packExps)
//	      and for its distances (24, packDist); ok, silent, pinned, before, readSeed, unexamined and extended
//	      (1 each); and the edits that the entry accounts for (17)
//
// With an extension, which holds all of these, the 40 bits are its reference (35) and the form of the
// expectations (memoExpNone and the others).
//
// The value of an entry has the place of its cell (memoCells), so the cell says nothing about it.
type memoCell struct{ key, data uint64 }

const (
	memoDistAt = 16
	memoFormAt = memoRefBits
	// memoRestBits is the number of the bits that an extension takes over.
	memoRestBits = 40
	memoExpMask  = 1<<memoDistAt - 1

	memoOKAt   = memoRestBits
	memoOK     = 1 << memoOKAt
	memoSilent = 1 << (memoRestBits + 1)
	// memoPinned keeps the entry from moving with an edit (memo.pin).
	memoPinned = 1 << (memoRestBits + 2)
	// memoBefore says that the call examined the unit before its position.
	memoBefore = 1 << (memoRestBits + 3)
	// memoReadSeed says that the evaluation read the seed of a growth (memoHit.readSeed).
	memoReadSeed = 1 << (memoRestBits + 4)
	// memoUnexamined says that the examined input is not recorded (memoHit.reach).
	memoUnexaminedAt = memoRestBits + 5
	memoUnexamined   = 1 << memoUnexaminedAt
	// memoNoReach is the distance to the examined end of such an entry, past every input.
	memoNoReach  = 1 << 31
	memoExtended = 1 << (memoRestBits + 6)

	memoGenShift = memoRestBits + 7
	memoGenMask  = (1<<(64-memoGenShift) - 1) << memoGenShift

	// memoValued marks a draft with a value (memoDraft.ref). A cell has no such bit, whose place is in the edits.
	memoValued = 1 << 63

	// The widths of the distances of a cell (packDist).
	memoReachBits = 12
	memoGapBits   = 6
	memoTailAt    = memoDistAt + memoReachBits
	memoBackAt    = memoTailAt + memoGapBits
	memoReachMask = 1<<memoReachBits - 1
	memoGapMask   = 1<<memoGapBits - 1

	// The codes of the expectations from memoPresentExp on stand for none or for that of a parse that records none,
	// in the lowest bit, and for something else in the 12 bits above it: up to memoLongExp a present set (packExps),
	// and from there the high bits of two distances (packRest). Each takes an eighth of the codes.
	memoSideBits   = 2 * memoGapBits
	memoPresentExp = 6 << (memoSideBits + 1)
	memoLongExp    = 7 << (memoSideBits + 1)
)

// memoGaps returns what packDist and packRest pack of the distances of an entry: the end of the examined input,
// and how far before it the match ends and the farthest failure lies. A call examines its match and looks at
// its failures, so neither lies behind. A failure has no end, and its first gap is 0. For an entry without a
// record of the examined input, the end or the farthest failure, whichever is later, stands for its end.
func memoGaps(ok, examined bool, end, reach, far uint) (_, tail, back uint) {
	if !examined {
		reach = far
		if ok {
			reach = max(end, far)
		}
	}
	if !ok {
		end = reach
	}
	return reach, reach - end, reach - far
}

// packDist packs the distances of an entry in 24 bits, and reports whether they fit: the examined end in 12, and
// the two gaps behind it (memoGaps) in 6 each.
func packDist(ok, examined bool, end, reach, far uint) (uint64, bool) {
	reach, tail, back := memoGaps(ok, examined, end, reach, far)
	return uint64(reach | tail&memoGapMask<<memoReachBits | back&memoGapMask<<(memoReachBits+memoGapBits)), reach>>memoReachBits|(tail|back)>>memoGapBits == 0
}

// packRest packs in 40 bits what an entry holds without an extension, and reports whether it fits: its distances
// (packDist), its expectations and its present set (packExps). An entry that looked far past its end, or failed
// far before the end of what it looked at, has the high bits of these gaps in the place of an expectation if
// it has neither a recorded one nor a present set. So each such entry fits that examined fewer than 4,096 positions.
func packRest(ok, examined bool, end, reach, far uint, exps []ExpID, present uint32) (uint64, bool) {
	dist, near := packDist(ok, examined, end, reach, far)
	n, fits := packExps(exps, present)
	if !near {
		reach, tail, back := memoGaps(ok, examined, end, reach, far)
		fits = fits && n <= 1 && (reach|tail|back)>>memoReachBits == 0
		n |= memoLongExp | uint64(tail>>memoGapBits<<1|back>>memoGapBits<<(memoGapBits+1))
	}
	return n | dist<<memoDistAt, fits
}

// packExps returns the expectations exps and the present set present in 16 bits, and whether they fit: none or one
// expectation (packExp), or a present set below 4,096 and at most the expectation of a parse that records none.
func packExps(exps []ExpID, present uint32) (uint64, bool) {
	n, fits := uint64(0), true
	if len(exps) != 0 {
		n, fits = packExp(exps[0])
	}
	if present != 0 {
		fits = fits && n <= 1 && present>>memoSideBits == 0
		n |= memoPresentExp | uint64(present)<<1
	}
	return n, fits && len(exps) <= 1
}

// The forms of the expectations of an entry with an extension.
const (
	memoExpNone   = 0 // the empty set
	memoExpInline = 1 // the one expectation memoExt.exp
	memoExpRare   = 2 // memoRare.expp and memoRare.expN, of more than one
)

// memoExt holds the fields of an entry that do not fit its cell.
type memoExt struct {
	// envp points to the first of the values of the rule's variables, which are the rest of the key, and
	// envN is their number; in an extension that no entry uses, envN names the next one.
	envp *any
	envN uint64
	// rare names the rare part of the entry in rares, or is 0.
	rare uint32
	// hash is the hash of the key (memoTable.hash), or 0 before a chain first needs it.
	hash uint32
	// shift is how far edits moved the entry since its value was last placed at its position.
	shift int32
	// present is the present set (memoHit.present).
	present uint32
	// end, reach and far are distances from the position; the end of a failure is 0.
	end, reach, far uint32
	exp             ExpID
}

// memoRare holds what few entries keep: the errors recovered in the call, recorded again on reuse; a
// set of more than one expectation, as the pointer to its first element and its length, which share the
// array of the kept set (Keep's arena); and a key that does not fit the cell (memoKey.packed). The
// errors are one pointer to an error or to a list, which the top bit of expN tells apart.
type memoRare struct {
	errp      unsafe.Pointer // *sxirvalue.SyntaxError, or *errList if expN&sideErrList != 0
	expp      *ExpID
	expN      uint32
	rule, min int32
	missing   bool
}

// sideErrList is the bit of memoRare.expN that says errp points to an errList. An expectation set
// holds distinct expectations, numbered by int32 (ExpID), so its length never reaches it.
const sideErrList = 1 << 31

// memoKey is the key of an entry besides its position. missing is the part that the engine's
// missing-token mode adds; the library passes false. ident selects the comparison of the values of a
// rule that only a Document memoizes (keysIdentical).
type memoKey struct {
	rule, min int32
	missing   bool
	ident     bool
	env       []any
}

const (
	memoKeyBits  = 64 - memoRefBits
	memoMinBits  = 8
	memoRuleBits = memoKeyBits - memoMinBits - 1
	// memoWideKey is the packed key of every key that does not fit: the entry holds it in its rare part.
	memoWideKey = 1<<memoKeyBits - 1
)

// packed returns the rule, the level and missing in memoKeyBits bits, or memoWideKey.
func (k *memoKey) packed() uint64 { return packedKey(k.rule, k.min, k.missing) }

// packedKey is memoKey.packed for a key that is not built.
func packedKey(rule, min int32, missing bool) uint64 {
	if uint32(rule) >= 1<<memoRuleBits-1 || uint32(min) >= 1<<memoMinBits {
		return memoWideKey
	}
	n := uint64(rule)<<(memoMinBits+1) | uint64(min)<<1
	if missing {
		n |= 1
	}
	return n
}

// hash returns the hash of the key (keyHash). It charges nothing: the call paid for the lookup of its key.
func (k *memoKey) hash() uint32 { return keyHash(k.rule, k.min, k.missing, k.env) }

// packExp returns the expectation x in 16 bits, never 0, and whether it fits.
func packExp(x ExpID) (uint64, bool) {
	if x == ExpFar {
		return 1, true
	}
	id := uint32(x &^ MsgBit)
	if id > 1<<15-3 {
		return 0, false
	}
	n := uint64(id) + 2
	if x&MsgBit != 0 {
		n |= 1 << 15
	}
	return n, n < memoPresentExp
}

// unpackExp returns the expectation that packExp packed as n.
func unpackExp(n uint64) ExpID {
	if n == 1 {
		return ExpFar
	}
	x := ExpID(n&(1<<15-1)) - 2
	if n&(1<<15) != 0 {
		x |= MsgBit
	}
	return x
}

// memoSlab allocates the records of a table in chunks that double from 64 records to 4,096. A record keeps
// its address and its reference as long as the table lives. A reference is the number of a block of 64
// records and the place there, which always lies in the block, so that a walk of a chain finds a record by
// two loads, of which only the first needs a check. No record has reference 0, whose place stays unused.
type memoSlab[T any] struct {
	// blocks holds the chunks in use, block by block.
	blocks []*[memoBlockLen]T
	next   memoRef // the reference of the next record, in cur unless it starts a block; 0 before the first
	cur    *[memoBlockLen]T
	// chunks holds the chunks, of which the first inUse are in use and the others are left from an earlier
	// parse (reset).
	chunks [][]T
	inUse  int
}

const (
	memoBlockLog    = 6
	memoBlockLen    = 1 << memoBlockLog
	memoChunkMaxLog = 12
)

// memoChunkLen returns the number of records of the chunk i.
func memoChunkLen(i int) int { return 1 << min(max(i-1, 0)+memoBlockLog, memoChunkMaxLog) }

// at returns the record that r, which is not 0, names.
func (s *memoSlab[T]) at(r memoRef) *T { return &s.blocks[r>>memoBlockLog][r&(memoBlockLen-1)] }

// take returns a new record and its reference. The record holds what an earlier parse left there if the
// table keeps its chunks uncleared (reset).
func (s *memoSlab[T]) take() (memoRef, *T) {
	x := s.takeInBlock()
	if x == nil {
		x = s.takeBlock()
	}
	return s.next - 1, x
}

// takeInBlock returns a new record of the block in use, whose reference is next-1 then, or nil if the next
// record starts a block. It is small enough to be inlined.
func (s *memoSlab[T]) takeInBlock() *T {
	r := s.next
	if r&(memoBlockLen-1) == 0 {
		return nil
	}
	s.next = r + 1
	return &s.cur[r&(memoBlockLen-1)]
}

// takeBlock is takeInBlock for a record that starts a block. It goes on to the next block, that of the next chunk
// if the blocks in use are full.
//
//go:noinline
func (s *memoSlab[T]) takeBlock() *T {
	r := s.next
	if int(r>>memoBlockLog) == len(s.blocks) {
		if len(s.blocks) > memoRefMask>>memoBlockLog {
			panic("internal error: the memo has more entries than a reference names")
		}
		if s.inUse == len(s.chunks) {
			s.chunks = append(s.chunks, make([]T, memoChunkLen(s.inUse)))
		}
		for c := s.chunks[s.inUse]; len(c) != 0; c = c[memoBlockLen:] {
			s.blocks = append(s.blocks, (*[memoBlockLen]T)(c))
		}
		s.inUse++
	}
	s.cur = s.blocks[r>>memoBlockLog]
	r = max(r, 1) // no record has reference 0
	s.next = r + 1
	return &s.cur[r&(memoBlockLen-1)]
}

// bytes returns the bytes of the chunks in use, whether kept from an earlier parse or new.
func (s *memoSlab[T]) bytes() uint64 {
	return uint64(len(s.blocks)) * uint64(unsafe.Sizeof([memoBlockLen]T{}))
}

// directory returns the bytes of the lists of the blocks and the chunks.
func (s *memoSlab[T]) directory() uint64 {
	return uint64(cap(s.blocks))*uint64(unsafe.Sizeof(s.blocks[0])) + uint64(cap(s.chunks))*uint64(unsafe.Sizeof(s.chunks[0]))
}

// reserved returns the bytes of the chunks, in use or not, and of their lists.
func (s *memoSlab[T]) reserved() uint64 {
	n := s.directory()
	for _, c := range s.chunks {
		n += uint64(len(c)) * uint64(unsafe.Sizeof(*new(T)))
	}
	return n
}

// reset empties the slab for the next parse. It keeps the leading chunks that fit the budget b after their
// lists, cleared where this parse used them.
func (s *memoSlab[T]) reset(b *keepBudget) {
	if len(s.chunks) == 0 {
		return // no parse has taken a record
	}
	if !b.keep(s.directory()) {
		*s = memoSlab[T]{}
		return
	}
	size := uint64(unsafe.Sizeof(*new(T)))
	k := 0
	for ; k < len(s.chunks) && b.keep(uint64(len(s.chunks[k]))*size); k++ {
		if k < s.inUse {
			clear(s.chunks[k])
		}
	}
	clear(s.chunks[k:])
	clear(s.blocks)
	s.chunks, s.blocks = s.chunks[:k], s.blocks[:0]
	s.next, s.cur, s.inUse = 0, nil, 0
}

// memoCells is the slab of the cells of a table (memoSlab), in two kinds of blocks: those of entries without a value,
// and those of entries with one, whose values stand in a block of their own at the same places. So the
// reference of an entry names its cell and its value, and its block tells whether it has one.
type memoCells[V any] struct {
	blocks []*[memoBlockLen]memoCell
	vals   []*[memoBlockLen]V // for each block the values of its entries, or nil
	kinds  [2]memoKind[V]     // of the entries without a value and of those with one
}

// memoKind is the state of memoCells for one kind of blocks.
type memoKind[V any] struct {
	next memoRef // the reference of the next record, in cur unless it starts a block; 0 before the first
	end  memoRef // the reference after the chunk in use
	cur  *[memoBlockLen]memoCell
	// cells and vals hold the chunks, of which the first inUse are in use.
	cells [][]memoCell
	vals  [][]V
	inUse int
}

// at returns the cell that r, which is not 0, names.
func (s *memoCells[V]) at(r memoRef) *memoCell {
	return &s.blocks[r>>memoBlockLog][r&(memoBlockLen-1)]
}

// take returns a new record of the kind and its reference.
func (s *memoCells[V]) take(kind int) (memoRef, *memoCell) {
	k := &s.kinds[kind&1]
	r := k.next
	if r&(memoBlockLen-1) == 0 {
		r = s.takeBlock(kind)
	}
	k.next = r + 1
	return r, &k.cur[r&(memoBlockLen-1)]
}

//go:noinline
func (s *memoCells[V]) takeBlock(kind int) memoRef {
	k := &s.kinds[kind]
	r := k.next
	if r == k.end {
		if len(s.blocks) > memoRefMask>>memoBlockLog {
			panic("internal error: the memo has more entries than a reference names")
		}
		if k.inUse == len(k.cells) {
			n := memoChunkLen(k.inUse)
			k.cells = append(k.cells, make([]memoCell, n))
			if kind == 1 {
				k.vals = append(k.vals, make([]V, n))
			}
		}
		r = memoRef(len(s.blocks)) << memoBlockLog
		for c := k.cells[k.inUse]; len(c) != 0; c = c[memoBlockLen:] {
			s.blocks = append(s.blocks, (*[memoBlockLen]memoCell)(c))
		}
		if kind == 1 {
			for c := k.vals[k.inUse]; len(c) != 0; c = c[memoBlockLen:] {
				s.vals = append(s.vals, (*[memoBlockLen]V)(c))
			}
		} else {
			for len(s.vals) < len(s.blocks) {
				s.vals = append(s.vals, nil)
			}
		}
		k.inUse++
		k.end = memoRef(len(s.blocks)) << memoBlockLog
	}
	k.cur = s.blocks[r>>memoBlockLog]
	return max(r, 1) // no record has reference 0
}

// bytes returns the bytes of the chunks in use, whether kept from an earlier parse or new.
func (s *memoCells[V]) bytes() uint64 {
	n := uint64(len(s.blocks)) * uint64(unsafe.Sizeof([memoBlockLen]memoCell{}))
	k := &s.kinds[1]
	for i := range k.inUse {
		n += uint64(len(k.vals[i])) * uint64(unsafe.Sizeof(*new(V)))
	}
	return n
}

// directory returns the bytes of the lists of the blocks and the chunks.
func (s *memoCells[V]) directory() uint64 {
	n := uint64(cap(s.blocks)+cap(s.vals)) * ptrBytes
	for i := range s.kinds {
		n += uint64(cap(s.kinds[i].cells)+cap(s.kinds[i].vals)) * 3 * ptrBytes
	}
	return n
}

// reserved returns the bytes of the chunks, in use or not, and of their lists.
func (s *memoCells[V]) reserved() uint64 {
	n := s.directory()
	for i := range s.kinds {
		for j, c := range s.kinds[i].cells {
			n += uint64(len(c)) * uint64(unsafe.Sizeof(memoCell{}))
			if i == 1 {
				n += uint64(len(s.kinds[i].vals[j])) * uint64(unsafe.Sizeof(*new(V)))
			}
		}
	}
	return n
}

// reset empties the slab for the next parse (memoSlab.reset). A new entry writes all of its cell, which refers to
// nothing, so only the values are cleared.
func (s *memoCells[V]) reset(b *keepBudget) {
	if len(s.blocks) == 0 && s.kinds[0].cells == nil && s.kinds[1].cells == nil {
		return // no parse has taken a record
	}
	if !b.keep(s.directory()) {
		*s = memoCells[V]{}
		return
	}
	for i := range s.kinds {
		k := &s.kinds[i]
		size := uint64(unsafe.Sizeof(memoCell{}))
		if i == 1 {
			size += uint64(unsafe.Sizeof(*new(V)))
		}
		n := 0
		for ; n < len(k.cells) && b.keep(uint64(len(k.cells[n]))*size); n++ {
			if i == 1 && n < k.inUse {
				clear(k.vals[n])
			}
		}
		clear(k.cells[n:])
		k.cells = k.cells[:n]
		if i == 1 {
			clear(k.vals[n:])
			k.vals = k.vals[:n]
		}
		k.next, k.end, k.cur, k.inUse = 0, 0, nil, 0
	}
	clear(s.blocks)
	clear(s.vals)
	s.blocks, s.vals = s.blocks[:0], s.vals[:0]
}

// reset empties the table for the next parse, which is of no Document. It keeps the slots and the chunks that
// fit the budget b, cleared only where this parse used them. What does not fit is dropped uncleared. It works in
// place, since a parse of a short text would pay more for copies of the table than for its entries.
func (t *memoTable[V]) reset(b *keepBudget) {
	if b.keep(uint64(cap(t.front)) * memoSlotBytes) {
		clear(t.slots) // the positions this parse reached; the rest is clear already
		t.front = t.front[:0]
	} else {
		t.front = nil
	}
	t.slots = t.front
	t.cells.reset(b)
	t.exts.reset(b)
	t.rares.reset(b)
	t.base, t.doc, t.free, t.freeExt = 0, nil, [2]memoRef{}, 0
	t.index, t.indexBytes, t.indexRoom, t.slotBytes, t.reach = nil, 0, 0, 0, 0
	t.holds = nil
	t.one = [1]ExpID{}
}

const memoSlotBytes = uint64(unsafe.Sizeof(uint64(0)))

// tableBytes returns the memory count of the table: the slots it has taken, its chunks in use, and the
// hash indexes of long chains.
func (t *memoTable[V]) tableBytes() uint64 {
	return t.slotBytes + t.doc.bytes() + t.indexBytes + t.cells.bytes() + t.exts.bytes() + t.rares.bytes()
}

// reserved returns the bytes of the storage of the table, in use or not (Document.CacheStats).
func (t *memoTable[V]) reserved() uint64 {
	return uint64(cap(t.front))*memoSlotBytes + t.doc.bytes() + t.indexBytes +
		t.cells.reserved() + t.exts.reserved() + t.rares.reserved()
}

// memoHit is an entry of a table at a position; the zero memoHit is none. The position is that of the
// entry's slot, since the entry keeps none of its own.
type memoHit[V comparable] struct {
	t   *memoTable[V]
	c   *memoCell
	r   memoRef // names c and its value; 0 where the table needs only the cell
	pos int
}

func (e memoHit[V]) found() bool { return e.c != nil }

// ext returns the extension of the entry, or nil.
func (e memoHit[V]) ext() *memoExt {
	if e.c.data&memoExtended == 0 {
		return nil
	}
	return e.t.exts.at(memoRef(e.c.data & memoRefMask))
}

// extend returns the extension of the entry, moving what its cell holds there if it has none.
func (e memoHit[V]) extend() *memoExt {
	if x := e.ext(); x != nil {
		return x
	}
	return e.newExt()
}

//go:noinline
func (e memoHit[V]) newExt() *memoExt {
	c := e.c
	r, x := e.t.takeExt()
	end, far := e.end()-e.pos, e.far()-e.pos
	n := e.exp()
	x.present = e.present()
	x.end, x.reach, x.far = uint32(end), uint32(e.reach()), uint32(far)
	form := uint64(memoExpNone)
	if n != 0 {
		form, x.exp = memoExpInline, unpackExp(n)
	}
	c.data = c.data>>memoRestBits<<memoRestBits | memoExtended | uint64(r) | form<<memoFormAt
	return x
}

// takeExt returns an extension that holds nothing but its rare part, and its reference.
func (t *memoTable[V]) takeExt() (memoRef, *memoExt) {
	r := t.freeExt
	if r == 0 {
		return t.exts.take()
	}
	x := t.exts.at(r)
	t.freeExt, x.envN = memoRef(x.envN), 0
	return r, x
}

// expForm returns the form of the expectations of an entry with an extension.
func (e memoHit[V]) expForm() uint64 {
	return e.c.data >> memoFormAt & (1<<(memoRestBits-memoFormAt) - 1)
}

// dropExt returns the extension x of the entry, cleared with its rare part, to the table. The cell
// keeps none of the fields of the extension.
func (e memoHit[V]) dropExt(x *memoExt) {
	t, c := e.t, e.c
	r := c.data & memoRefMask
	if t.holds != nil {
		t.holds.drop(e.extRecs())
		t.holds.dropKey(x.env())
	}
	if x.rare != 0 {
		*t.rareOf(x) = memoRare{}
	}
	*x = memoExt{rare: x.rare, envN: uint64(t.freeExt)}
	t.freeExt = memoRef(r)
	c.data = c.data >> memoRestBits << memoRestBits &^ memoExtended
}

// rare returns the rare part of the entry, giving it one if it has none.
func (e memoHit[V]) rare() *memoRare {
	x := e.extend()
	if x.rare == 0 {
		r, _ := e.t.rares.take()
		if r > math.MaxUint32 {
			panic("internal error: more memo entries have a rare part than a reference names")
		}
		x.rare = uint32(r)
	}
	return e.t.rareOf(x)
}

// rareOf returns the rare part of the extension x, which has one.
func (t *memoTable[V]) rareOf(x *memoExt) *memoRare { return t.rares.at(memoRef(x.rare)) }

// valued reports whether the entry has a value.
func (e memoHit[V]) valued() bool { return e.t.cells.vals[e.r>>memoBlockLog] != nil }

// value returns the value of the entry.
func (e memoHit[V]) value() V {
	if b := e.t.cells.vals[e.r>>memoBlockLog]; b != nil {
		return b[e.r&(memoBlockLen-1)]
	}
	return *new(V)
}

func (e memoHit[V]) ok() bool { return e.c.data&memoOK != 0 }

// silent reports that the result was computed inside a lookahead without recording expectations;
// outside lookaheads it is computed again.
func (e memoHit[V]) silent() bool { return e.c.data&memoSilent != 0 }
func (e memoHit[V]) pinned() bool { return e.c.data&memoPinned != 0 }

// before reports whether the call examined the unit before its position.
func (e memoHit[V]) before() bool { return e.c.data&memoBefore != 0 }

// readSeed reports whether the evaluation that made the result of the entry, a result of a Document
// parse, read the seed of a growth that ended within it, itself or by reusing a result whose evaluation
// did (Parser.seedRead).
func (e memoHit[V]) readSeed() bool { return e.c.data&memoReadSeed != 0 }

// vgen returns the number of edits of the Document that the entry accounts for. A parse from scratch
// leaves it 0.
func (e memoHit[V]) vgen() uint32 { return uint32(e.c.data >> memoGenShift) }

func (e memoHit[V]) setVgen(g uint32) {
	e.c.data = e.c.data&^memoGenMask | uint64(g)<<memoGenShift
}

// memoLong returns 1 if the cell with the word data holds the high bits of two distances (packRest), and 0 if not.
func memoLong(data uint64) uint64 {
	return (data&memoExpMask + (1<<memoDistAt - memoLongExp)) >> memoDistAt
}

// memoReach, memoEnd and memoFar return the distances that the word data of a cell without an extension holds.
func memoReach(data uint64) uint64 {
	return data>>memoDistAt&memoReachMask | data>>memoUnexaminedAt&1*memoNoReach
}

func memoEnd(data uint64) uint64 {
	return (data>>memoDistAt&memoReachMask - data>>memoTailAt&memoGapMask - data<<(memoGapBits-1)&(memoGapMask<<memoGapBits)*memoLong(data)) * (data >> memoOKAt & 1)
}

func memoFar(data uint64) uint64 {
	return data>>memoDistAt&memoReachMask - data>>memoBackAt&memoGapMask - data>>1&(memoGapMask<<memoGapBits)*memoLong(data)
}

// end returns the end of the match, and the position for a failure, which has none.
func (e memoHit[V]) end() int {
	d := e.c.data
	if d&memoExtended != 0 {
		return e.pos + int(e.t.exts.blocks[d&memoRefMask>>memoBlockLog][d%memoBlockLen].end)
	}
	return e.pos + int(memoEnd(d))
}

// reach returns the distance from the position to the end of the input that the call examined. An entry
// without that record (examine), which is pinned too, reaches past every input (memoNoReach), so that every
// edit removes it.
func (e memoHit[V]) reach() int {
	d := e.c.data
	if d&memoExtended != 0 {
		return int(e.t.exts.blocks[d&memoRefMask>>memoBlockLog][d%memoBlockLen].reach)
	}
	return int(memoReach(d))
}

// examined returns the end of the input that the call examined.
func (e memoHit[V]) examined() int { return e.pos + e.reach() }

// far returns the farthest failure position of the call; exps returns the expectations there.
func (e memoHit[V]) far() int {
	d := e.c.data
	if d&memoExtended != 0 {
		return e.pos + int(e.t.exts.blocks[d&memoRefMask>>memoBlockLog][d%memoBlockLen].far)
	}
	return e.pos + int(memoFar(d))
}

// exp returns the code of the expectation of an entry without an extension (packExp), or 0.
func (e memoHit[V]) exp() uint64 {
	n := e.c.data & memoExpMask
	if n >= memoPresentExp {
		n &= 1
	}
	return n
}

// exps returns the expectations at far. The slice is valid until the next call of exps on an entry of
// the table (MergeExpected copies it).
func (e memoHit[V]) exps() []ExpID {
	if e.c.data&memoExtended != 0 {
		return e.extExps()
	}
	n := e.exp()
	if n == 0 {
		return nil
	}
	e.t.one[0] = unpackExp(n)
	return e.t.one[:]
}

// extExps is exps for an entry with an extension.
func (e memoHit[V]) extExps() []ExpID {
	x := e.ext()
	switch e.expForm() {
	case memoExpNone:
		return nil
	case memoExpInline:
		e.t.one[0] = x.exp
		return e.t.one[:]
	}
	r := e.t.rareOf(x)
	return unsafe.Slice(r.expp, r.expN&^sideErrList)
}

// present returns the present set of the entry: the set of growths (growRec.growthBit), each a leader
// at a binding level, that were in progress at the position when a result of a rule of their cycle was
// evaluated; it is reused only where every growth in progress there is in the set. Its bits are below 32.
func (e memoHit[V]) present() uint32 {
	if x := e.ext(); x != nil {
		return x.present
	}
	d := e.c.data
	if d&memoExpMask>>(memoSideBits+1) != memoPresentExp>>(memoSideBits+1) {
		return 0
	}
	return uint32(d >> 1 & (1<<memoSideBits - 1))
}

// recs returns the errors recovered in the call.
func (e memoHit[V]) recs() recEntry {
	if e.c.data&memoExtended == 0 {
		return recEntry{}
	}
	return e.extRecs()
}

// extRecs is recs for an entry with an extension.
func (e memoHit[V]) extRecs() recEntry {
	x := e.ext()
	if x.rare == 0 {
		return recEntry{}
	}
	r := e.t.rareOf(x)
	if r.expN&sideErrList != 0 {
		return recEntry{list: (*errList)(r.errp)}
	}
	return recEntry{err: (*sxirvalue.SyntaxError)(r.errp)}
}

// shift returns how far edits moved the entry since its value was last placed at its position.
func (e memoHit[V]) shift() int32 {
	if x := e.ext(); x != nil {
		return x.shift
	}
	return 0
}

// env returns the values of the rule's variables at the call.
func (x *memoExt) env() []any {
	if x.envN != 0 {
		return unsafe.Slice(x.envp, x.envN)
	}
	return nil
}

// key returns the key of the entry.
func (e memoHit[V]) key() memoKey {
	n := e.c.key >> memoRefBits
	x := e.ext()
	if n == memoWideKey {
		r := e.t.rareOf(x)
		return memoKey{rule: r.rule, min: r.min, missing: r.missing, env: x.env()}
	}
	k := memoKey{rule: int32(n >> (memoMinBits + 1)), min: int32(n >> 1 & (1<<memoMinBits - 1)), missing: n&1 != 0}
	if x != nil {
		k.env = x.env()
	}
	return k
}

// setPresent sets the present set of the entry to s.
func (e memoHit[V]) setPresent(s uint32) {
	if d := e.c.data; d&memoExtended == 0 && d&memoExpMask < memoLongExp {
		if n, fits := packExps(e.exps(), s); fits {
			e.c.data = e.c.data&^memoExpMask | n
			return
		}
	}
	e.extend().present = s
}

// setExpectedExt sets the distance of the farthest failure position of the call and the expectations there
// in the extension of the entry.
func (e memoHit[V]) setExpectedExt(far uint32, exps []ExpID) {
	x := e.extend()
	x.far, x.exp = far, 0
	if x.rare != 0 {
		r := e.t.rareOf(x)
		r.expp, r.expN = nil, r.expN&sideErrList
	}
	form := uint64(memoExpNone)
	switch len(exps) {
	case 0:
	case 1:
		form, x.exp = memoExpInline, exps[0]
	default:
		r := e.rare()
		r.expp, r.expN = unsafe.SliceData(exps), r.expN&sideErrList|uint32(len(exps))
		form = memoExpRare
	}
	e.c.data = e.c.data&^((1<<(memoRestBits-memoFormAt)-1)<<memoFormAt) | form<<memoFormAt
}

// setRecs sets the errors recovered in the call of the entry to rs, which has some.
func (e memoHit[V]) setRecs(rs recEntry) {
	r := e.rare()
	if rs.list != nil {
		r.errp = unsafe.Pointer(rs.list)
		r.expN |= sideErrList
		return
	}
	r.errp = unsafe.Pointer(rs.err)
	r.expN &^= sideErrList
}

// movable reports whether an edit before the entry moves it: the positions of recovered errors and of a
// pinned result do not move with the input.
func (e memoHit[V]) movable() bool { return !e.pinned() && e.recs().None() }

// advance records that the entry accounts for the first applied edits of the log, which moved its value
// by shift positions. The distances of the entry do not change.
func (e memoHit[V]) advance(applied int, shift int32) {
	e.setVgen(uint32(applied))
	if shift != 0 && e.valued() {
		e.extend().shift += shift
	}
}

// place replaces the value of the entry, whose pending shift v takes, and gives up the extension of the
// entry if only the shift needed one.
func (e memoHit[V]) place(v V) {
	e.t.cells.vals[e.r>>memoBlockLog][e.r&(memoBlockLen-1)] = v
	x := e.ext()
	x.shift = 0
	form := e.expForm()
	if x.envN != 0 || form == memoExpRare || e.c.key>>memoRefBits == memoWideKey || x.rare != 0 && e.t.rareOf(x).errp != nil {
		return
	}
	var exps []ExpID
	if form == memoExpInline {
		exps = unsafe.Slice(&x.exp, 1)
	}
	rest, fits := packRest(e.ok(), e.c.data&memoUnexamined == 0, uint(x.end), uint(x.reach), uint(x.far), exps, x.present)
	if fits {
		e.dropExt(x)
		e.c.data |= rest
	}
}

// setKeyExt sets the parts of the key k that the extension of the entry holds.
func (e memoHit[V]) setKeyExt(k *memoKey, packed uint64) {
	x := e.extend()
	if len(k.env) != 0 {
		x.envp, x.envN = unsafe.SliceData(k.env), uint64(len(k.env))
	}
	if packed == memoWideKey {
		r := e.rare()
		r.rule, r.min, r.missing = k.rule, k.min, k.missing
	}
}

// matches reports whether the entry c has the key k, which packs as packed.
func (t *memoTable[V]) matches(c *memoCell, k *memoKey, packed uint64) bool {
	if c.key>>memoRefBits != packed {
		return false
	}
	if c.data&memoExtended == 0 {
		return len(k.env) == 0
	}
	return t.matchesExt(c, k, packed)
}

//go:noinline
func (t *memoTable[V]) matchesExt(c *memoCell, k *memoKey, packed uint64) bool {
	x := t.exts.at(memoRef(c.data & memoRefMask))
	if packed == memoWideKey {
		if r := t.rareOf(x); r.rule != k.rule || r.min != k.min || r.missing != k.missing {
			return false
		}
	}
	if k.ident {
		return keysIdentical(x.env(), k.env)
	}
	return keysEqual(x.env(), k.env)
}

// identEqual compares two key values for a lookup of a rule that only a Document parse memoizes
// (memoBindings): two strings are equal if the same assignment bound them, the stamps of the
// assignments being equal, which costs a constant, or if no assignment bound either and they are equal,
// as the initial values of a variable are, which the grammar bounds. A string that another assignment
// bound, even an equal one, is a miss, and a miss is sound, since the rule is then evaluated and that
// work counts.
func identEqual(l, r any) bool {
	switch l := l.(type) {
	case assigned:
		m, ok := r.(assigned)
		return ok && l.stamp == m.stamp
	case string:
		m, ok := r.(string)
		return ok && l == m
	}
	return l == r
}

// keysIdentical is keysEqual under identEqual, which costs a constant per variable.
func keysIdentical(l, r []any) bool {
	if len(l) != len(r) {
		return false
	}
	for i, v := range l {
		if !identEqual(v, r[i]) {
			return false
		}
	}
	return true
}

// keysEqual reports whether two memo keys are equal under the interface equality of rawValueEqual. The
// comparison charges nothing: the call paid for the lookup of its key, which its size bounds.
func keysEqual(l, r []any) bool {
	if len(l) != len(r) {
		return false
	}
	for i, v := range l {
		if s, ok := v.(string); ok {
			if t, ok := r[i].(string); !ok || s != t {
				return false
			}
		} else if v != r[i] {
			return false
		}
	}
	return true
}

// retire returns the entry c, which r names and no chain holds, to the free list, dropping what it
// refers to. Its cell stays one of its kind (memoCells).
func (t *memoTable[V]) retire(c *memoCell, r memoRef) {
	e := memoHit[V]{t: t, c: c, r: r}
	if x := e.ext(); x != nil {
		e.dropExt(x)
	}
	list := 0
	if v := t.cells.vals[r>>memoBlockLog]; v != nil {
		v[r&(memoBlockLen-1)] = *new(V)
		list = 1
	}
	*c = memoCell{key: uint64(t.free[list])}
	t.free[list] = r
}

// memoLagged reports whether a lookup in a parse after gen edits treats c as a miss because it lags
// behind more than pendingEditLimit edits (advanceEntry).
func memoLagged(c *memoCell, gen uint32) bool {
	return gen-uint32(c.data>>memoGenShift) > pendingEditLimit
}

// outOfReach reports whether no lookup of this parse or of a later one finds c: its key holds the value
// of an assignment of an earlier parse (assigned), whose stamp the Document's counter had passed when
// this parse started (reach). A parse starts with the initial values of the variables and stamps every
// assignment anew, so no variable holds that value again. An initial value is a plain string, which keeps
// no entry out of reach.
func (t *memoTable[V]) outOfReach(c *memoCell) bool {
	if t.reach == 0 || c.data&memoExtended == 0 {
		return false
	}
	for _, v := range t.exts.at(memoRef(c.data & memoRefMask)).env() {
		if a, ok := v.(assigned); ok && a.stamp <= t.reach {
			return true
		}
	}
	return false
}

// stale reports whether a parse after gen edits drops c where a walk meets it: whether it lags behind
// (memoLagged) or is out of reach (outOfReach). No entry becomes stale during a parse.
func (t *memoTable[V]) stale(c *memoCell, gen uint32) bool {
	return memoLagged(c, gen) || t.outOfReach(c)
}

// setLink makes the link of a chain name r.
func setLink(link *uint64, r memoRef) { *link = *link&^memoRefMask | uint64(r) }

// cellOf returns the cell that the link names, or nil.
func (t *memoTable[V]) cellOf(link uint64) *memoCell {
	if link&memoRefMask == 0 {
		return nil
	}
	return t.cells.at(memoRef(link & memoRefMask))
}

// slot returns the slot i, that of the position base+i, or nil if the table has none there. The caller
// stores no entry through it (needSlot).
func (t *memoTable[V]) slot(i int) *uint64 {
	head := t.plainSlot(i)
	if head == nil && t.doc != nil {
		head = t.doc.at(i)
	}
	return head
}

// plainSlot is slot for a table without chunks, and nil in a Document. It is inlined, and comes first in a
// lookup and a store, so that a parse from scratch does not ask for chunks.
func (t *memoTable[V]) plainSlot(i int) *uint64 {
	if uint(i) < uint(len(t.slots)) {
		return &t.slots[i]
	}
	return nil
}

// vacant reports that a table without chunks holds no entry at the position pos, so that a lookup there finds
// none: most that miss are past the last position with an entry. It answers them without a key and without a
// call; false says nothing.
func (t *memoTable[V]) vacant(pos int) bool {
	if i := pos - t.base; uint(i) < uint(len(t.slots)) {
		return t.slots[i] == 0
	}
	return t.doc == nil
}

// heldSlot is needSlot for a slot in the plain chunk found last, and nil for any other.
func (t *memoTable[V]) heldSlot(i int) *uint64 {
	d := t.doc
	if d == nil {
		return nil
	}
	j := i - d.lo
	if uint(j) >= uint(len(d.cur)) {
		return nil
	}
	if w := j >> 6; d.cur[j] == 0 && uint(w) < uint(len(d.marks)) {
		d.marks[w].mask |= 1 << (j & 63)
	}
	return &d.cur[j]
}

// needSlot returns the slot i for a store, growing the table to hold it, up to positions (growSlots).
func (t *memoTable[V]) needSlot(i, positions int) *uint64 {
	if t.doc != nil {
		return t.doc.need(i, positions)
	}
	if n := len(t.slots); i < cap(t.slots) {
		if i >= n {
			t.slots = t.slots[:i+1]
			t.slotBytes += uint64(i+1-n) * memoSlotBytes
		}
		return &t.slots[i]
	}
	var added int
	t.slots, added = growSlots(t.slots, i, positions)
	t.front = t.slots[:0]
	t.slotBytes += uint64(added) * memoSlotBytes
	return &t.slots[i]
}

// dropSlot lets go of the slot i, whose chain a lookup has emptied, in the table of a Document, which holds
// no slot for most positions without entries.
func (t *memoTable[V]) dropSlot(i int) {
	if t.doc != nil {
		t.doc.drop(i)
	}
}

// empty reports whether the table has no slots.
func (t *memoTable[V]) empty() bool { return len(t.slots) == 0 && (t.doc == nil || t.doc.n == 0) }

// unlink removes from its chain the stale entry c that link names, and retires it. No index holds a stale
// entry (indexed).
func (t *memoTable[V]) unlink(link *uint64, c *memoCell) {
	r := memoRef(*link & memoRefMask)
	setLink(link, memoRef(c.key&memoRefMask))
	t.retire(c, r)
}

// dropIndexes drops the hash indexes of the table: a Document parse that ends drops its own (endParse), so that the
// index of a position tells that this parse removed the stale entries of the chain (indexed), and a
// Document retains none between its parses.
func (t *memoTable[V]) dropIndexes() { t.index, t.indexBytes, t.indexRoom = nil, 0, 0 }

// endParse ends a parse of the Document of the table: it drops the indexes, and the slots take the form
// that they keep until the next parse (docSlots.close).
func (t *memoTable[V]) endParse() {
	t.dropIndexes()
	t.doc.close()
}

// find returns the link of the chain at a slot, which is head, that names the entry with the key k, and
// the entry, or the link after the last entry that it compared and nil. It compares at most memoScan
// entries and removes the stale ones it meets (stale), so that the entries of earlier texts and parses
// that a Document retains, and the work of a walk that compares them, stay bounded. The walk charges
// nothing: the call paid for the lookup of its key, and each entry is removed once, after the counted
// call that stored it.
func (t *memoTable[V]) find(head *uint64, k *memoKey, packed uint64, gen uint32) (link *uint64, c *memoCell) {
	reach := t.reach != 0
	aged := reach || gen > pendingEditLimit // otherwise no entry is stale
	link = head
	next := *head
	for n := memoScan; n > 0 && next&memoRefMask != 0; {
		c := t.cells.at(memoRef(next & memoRefMask))
		if aged && (memoLagged(c, gen) || reach && t.outOfReach(c)) {
			t.unlink(link, c)
			next = *link
			continue
		}
		next = c.key
		if next>>memoRefBits == packed && t.matches(c, k, packed) {
			return link, c
		}
		link = &c.key
		n--
	}
	return link, nil
}

// indexed returns the hash index of the chain at the slot i, which is head, for a walk that passed the
// first memoScan entries and stopped at link, or nil if no entry stands behind them. The walk that builds
// the index removes the stale entries of the rest of the chain first, so that the index holds none. An
// index belongs to one parse (dropIndexes), during which no entry becomes stale: while the slot has one,
// nothing is left to remove.
func (t *memoTable[V]) indexed(i int, head, link *uint64, gen uint32) memoIndex[memoRef] {
	if t.cellOf(*link) == nil {
		return nil
	}
	if ix := t.index[t.base+i]; ix != nil {
		return ix
	}
	for rest := link; ; {
		c := t.cellOf(*rest)
		if c == nil {
			break
		}
		if t.stale(c, gen) {
			t.unlink(rest, c)
			continue
		}
		rest = &c.key
	}
	if t.cellOf(*link) == nil {
		return nil
	}
	return indexAt(&t.index, &t.indexBytes, t.base+i, memoRef(*head&memoRefMask), func(r memoRef) memoRef { return memoRef(t.cells.at(r).key & memoRefMask) }, func(r memoRef) uint32 { return t.hash(t.cells.at(r)) })
}

// hash returns the hash of the key of c for the index of its chain and for a join of two chains
// (joinCopies). An entry with an extension keeps it there, so that a key with values is hashed once, however
// many parses and edits read its hash; the hash of any other key costs a constant.
func (t *memoTable[V]) hash(c *memoCell) uint32 {
	e := memoHit[V]{t: t, c: c}
	k, x := e.key(), e.ext()
	if x == nil {
		return k.hash()
	}
	if x.hash == 0 {
		x.hash = k.hash()
	}
	return x.hash
}

// get returns the entry at pos with the key k in a parse after gen edits, or none. The lookup charges
// nothing: it compares at most a constant number of entries and then probes the index of the position,
// so it costs at most a constant plus the size of the key.
func (t *memoTable[V]) get(pos int, k *memoKey, gen uint32) memoHit[V] {
	i := pos - t.base
	head := t.plainSlot(i)
	if d := t.doc; d != nil {
		if head = d.near(i); head == nil {
			head = d.find(i)
		}
	}
	if head == nil || *head == 0 {
		return memoHit[V]{}
	}
	packed := k.packed()
	if first := *head; len(k.env) == 0 {
		// Most hits are the first entry of the list, without an extension: its cell alone has the whole key
		// (a wide one needs an extension), and only an entry with one can be out of reach.
		c := t.cellOf(first)
		if c.key>>memoRefBits == packed && c.data&memoExtended == 0 && !memoLagged(c, gen) {
			return memoHit[V]{t, c, memoRef(first & memoRefMask), pos}
		}
	}
	link, c := t.find(head, k, packed, gen)
	if c != nil {
		return memoHit[V]{t, c, memoRef(*link & memoRefMask), pos}
	}
	if *link&memoRefMask == 0 {
		if link == head {
			t.dropSlot(i)
		}
		return memoHit[V]{}
	}
	return t.getIndexed(pos, i, head, link, k, packed, gen)
}

//go:noinline
func (t *memoTable[V]) getIndexed(pos, i int, head, link *uint64, k *memoKey, packed uint64, gen uint32) memoHit[V] {
	ix := t.indexed(i, head, link, gen)
	if ix == nil {
		return memoHit[V]{}
	}
	_, r := ix.probe(k.hash(), func(r memoRef) bool { return t.matches(t.cells.at(r), k, packed) })
	if r == 0 {
		return memoHit[V]{}
	}
	return memoHit[V]{t: t, c: t.cells.at(r), r: r, pos: pos}
}

// memoDraft is the result of a rule call on its way into the table: its call fills it, and store writes the
// cell of its entry once, complete. A draft that names only its position is a failure without expectations
// whose examined input is not recorded, so that every edit removes its entry (reach).
type memoDraft[V comparable] struct {
	v V
	// ref holds the attributes of memoCell.data: memoValued if v is not zero, memoOK, memoSilent, memoBefore, memoReadSeed and memoPinned.
	ref uint64
	pos int
	// end is the end of the match, which counts only for a success.
	end int
	// reach is the distance to the end of the examined input, which counts only once examine has recorded
	// it (examined), and far the distance to the farthest failure position.
	reach, far uint
	examined   bool
	present    uint32
	exps       []ExpID
	recs       recEntry
}

// memoAttrs returns the attributes of a draft that has a value if valued, with the outcome ok, computed inside a
// lookahead if silent (memoDraft.ref).
func memoAttrs(valued, ok, silent bool) (ref uint64) {
	if valued {
		ref = memoValued
	}
	if ok {
		ref |= memoOK
	}
	if silent {
		ref |= memoSilent
	}
	return ref
}

// plain reports whether d has neither a present set nor errors, which put does not take.
func (d *memoDraft[V]) plain() bool { return d.present == 0 && d.recs.None() }

// setExpected sets the farthest failure position of the call and the expectations there.
func (d *memoDraft[V]) setExpected(far int, exps []ExpID) { d.far, d.exps = uint(far-d.pos), exps }

// examine records the input that the call examined, from the position, or from the unit before it if
// before, to end.
func (d *memoDraft[V]) examine(before bool, end int) {
	if before {
		d.ref |= memoBefore
	}
	d.reach, d.examined = uint(end-d.pos), true
}

// setReadSeed records whether the evaluation read the seed of a growth (memoHit.readSeed).
func (d *memoDraft[V]) setReadSeed(read bool) {
	if read {
		d.ref |= memoReadSeed
	}
}

// pin keeps the entry from moving with an edit.
func (d *memoDraft[V]) pin() { d.ref |= memoPinned }

// store stores the draft d under the key k in a parse after gen edits. It joins it with the entry of that
// key if a lookup would return that one (current), so that a store never narrows the calls that a current
// entry answers (see "Evaluations of Rules" in spec/runtime/parsing.md): the entry stays if it was computed
// outside a lookahead and d inside one, and otherwise d replaces it, and either way the entry holds the
// present sets of both. Both read no growing result, so each is the result of the call outside every
// context: neither makes a call at the position that a growth of either present set would answer, and the
// result holds in every context whose growths are in their union.
//
// A draft below base is stored nowhere. The slots grow up to positions (growSlots). The store charges
// nothing: it follows the evaluation of a body that counted, and its walk costs what that of get does.
func (t *memoTable[V]) store(d *memoDraft[V], k *memoKey, gen uint32, positions int, current func(x memoHit[V]) bool) {
	i := d.pos - t.base
	if i < 0 {
		return
	}
	head := t.plainSlot(i)
	if head == nil {
		if head = t.heldSlot(i); head == nil {
			head = t.needSlot(i, positions)
		}
	}
	packed := k.packed()
	if *head != 0 {
		link, c := t.find(head, k, packed, gen)
		if c != nil {
			t.update(i, head, memoRef(*link&memoRefMask), d, k, packed, gen, current)
			return
		}
		if *link&memoRefMask != 0 {
			t.storeIndexed(i, head, link, d, k, packed, gen, current)
			return
		}
	}
	*head = uint64(t.write(nil, *head, d, k, packed, gen))
}

// put is store for what most stores are, and reports whether it stored: a new entry that is a cell alone, under the
// packed key of a key without variables, for which the table has a slot and a cell at hand. The entry is
// that of a draft with v, the attributes ref (memoAttrs), the position pos, the end, the distance reach to the end of
// the examined input if examined, and far and exps, without a present set and without errors. It leaves every other
// store to store, before it takes a record. Its callers offer it the entries of a parse without pending edits only:
// after an edit it seldom takes one. Its caller needs no draft, and it calls no function, so the whole store
// keeps its state in registers: a draft in memory and the three calls of store, find and write cost more than the
// store. So it packs the cell as write does, and not by a function that both call. It takes the same slot, records and
// place in the chain as store.
func (t *memoTable[V]) put(v V, ref uint64, pos, end int, examined bool, reach, far uint, exps []ExpID, packed uint64, gen uint32) bool {
	i := pos - t.base
	if i < 0 || t.reach != 0 || gen > pendingEditLimit || packed == memoWideKey {
		return false // find may have entries to remove (stale)
	}
	var head *uint64
	if n := len(t.slots); i < n {
		head = &t.slots[i]
	} else if i < cap(t.slots) {
		t.slots = t.slots[:i+1]
		t.slotBytes += uint64(i+1-n) * memoSlotBytes
		head = &t.slots[i]
	} else if head = t.heldSlot(i); head == nil {
		return false
	}
	for n, next := memoScan, *head; next&memoRefMask != 0; n-- {
		next = t.cells.at(memoRef(next & memoRefMask)).key
		if n == 0 || next>>memoRefBits == packed {
			return false
		}
	}
	list := ref >> 63
	ref = ref&^memoValued | uint64(gen)<<memoGenShift
	if !examined {
		ref |= memoPinned | memoUnexamined
	}
	dist, near := packDist(ref&memoOK != 0, examined, uint(end-pos), reach, far)
	exp, one := uint64(0), true
	if len(exps) != 0 {
		exp, one = packExp(exps[0])
	}
	if !near || !one || len(exps) > 1 {
		return false
	}
	r := t.free[list&1]
	var c *memoCell
	if r != 0 {
		c = t.cells.at(r)
		t.free[list&1] = memoRef(c.key & memoRefMask)
	} else {
		s := &t.cells.kinds[list&1]
		if r = s.next; r&(memoBlockLen-1) == 0 {
			return false
		}
		s.next = r + 1
		c = &s.cur[r&(memoBlockLen-1)]
	}
	if list != 0 {
		t.cells.vals[r>>memoBlockLog][r&(memoBlockLen-1)] = v
	}
	c.key = *head&memoRefMask | packed<<memoRefBits
	c.data = ref | exp | dist<<memoDistAt
	*head = uint64(r)
	return true
}

// storeIndexed is store for a chain whose first entries, up to link, do not have the key.
//
//go:noinline
func (t *memoTable[V]) storeIndexed(i int, head, link *uint64, d *memoDraft[V], k *memoKey, packed uint64, gen uint32, current func(x memoHit[V]) bool) {
	ix := t.indexed(i, head, link, gen)
	if ix == nil {
		*head = uint64(t.write(nil, *head, d, k, packed, gen))
		return
	}
	slot, r := ix.probe(k.hash(), func(r memoRef) bool { return t.matches(t.cells.at(r), k, packed) })
	if r != 0 {
		t.update(i, head, r, d, k, packed, gen, current)
		return
	}
	n := len(ix)
	*head = uint64(t.write(nil, *head, d, k, packed, gen))
	ix[slot] = memoRef(*head & memoRefMask)
	t.indexBytes += uint64(len(ix)-n) * memoIndexEntryBytes
}

// update joins the draft d with the entry c of its key in the chain at the slot i, which is head (store).
// An entry that d replaces keeps its cell, unless one of the two has a value and the other has none.
func (t *memoTable[V]) update(i int, head *uint64, old memoRef, d *memoDraft[V], k *memoKey, packed uint64, gen uint32, current func(x memoHit[V]) bool) {
	c := t.cells.at(old)
	x := memoHit[V]{t: t, c: c, r: old, pos: d.pos}
	if present := x.present(); current(x) {
		if d.ref&memoSilent != 0 && !x.silent() {
			x.setPresent(present | d.present)
			return
		}
		d.present |= present
	}
	if val := t.cells.vals[old>>memoBlockLog]; (d.ref&memoValued != 0) == (val != nil) {
		if ext := x.ext(); ext != nil {
			x.dropExt(ext)
		}
		if val != nil {
			val[old&(memoBlockLen-1)] = d.v
		}
		t.write(c, c.key, d, k, packed, gen)
		return
	}
	ix := t.index[t.base+i]
	var slot uint32
	if ix != nil {
		slot, _ = ix.probe(t.hash(c), func(r memoRef) bool { return r == old })
	}
	link := head
	for y := t.cellOf(*link); y != c; y = t.cellOf(*link) {
		link = &y.key
	}
	r := t.write(nil, c.key, d, k, packed, gen)
	setLink(link, r)
	t.retire(c, old)
	if ix != nil {
		ix[slot] = r
	}
}

// write fills the cell c, which has no extension and beside which the value of d already stands, or a new
// cell if c is nil, with the draft d under the key k and the entry that next names as the next one of its chain:
// with one store of each word if they hold the entry. It returns the reference of a new cell.
func (t *memoTable[V]) write(c *memoCell, next uint64, d *memoDraft[V], k *memoKey, packed uint64, gen uint32) (r memoRef) {
	list := d.ref >> 63
	ref := d.ref&^memoValued | uint64(gen)<<memoGenShift
	if c == nil {
		if r = t.free[list&1]; r != 0 {
			c = t.cells.at(r)
			t.free[list&1] = memoRef(c.key & memoRefMask)
		} else {
			r, c = t.cells.take(int(list & 1))
		}
		if list != 0 {
			t.cells.vals[r>>memoBlockLog][r&(memoBlockLen-1)] = d.v
		}
	}
	key := next&memoRefMask | packed<<memoRefBits
	end := uint(0)
	if ref&memoOK != 0 {
		end = uint(d.end - d.pos)
	}
	if !d.examined {
		ref |= memoPinned | memoUnexamined
	}
	dist, near := packDist(ref&memoOK != 0, d.examined, end, d.reach, d.far)
	exp, one := uint64(0), true
	if len(d.exps) != 0 {
		exp, one = packExp(d.exps[0])
	}
	c.key = key
	if near && one && len(d.exps) <= 1 && d.present == 0 && len(k.env) == 0 && packed != memoWideKey && d.recs.None() {
		c.data = ref | exp | dist<<memoDistAt
		return r
	}
	t.writeRest(c, d, k, packed, ref, uint32(end))
	return r
}

// writeRest is the rest of write for an entry with a present set or distant ends, which the cell may still hold
// (packRest), and for one that needs an extension: ref is the word of its attributes, and end the distance to its
// end.
//
//go:noinline
func (t *memoTable[V]) writeRest(c *memoCell, d *memoDraft[V], k *memoKey, packed, ref uint64, end uint32) {
	if len(k.env) == 0 && packed != memoWideKey && d.recs.None() {
		if rest, fits := packRest(ref&memoOK != 0, d.examined, uint(end), d.reach, d.far, d.exps, d.present); fits {
			c.data = ref | rest
			return
		}
	}
	e := memoHit[V]{t: t, c: c, pos: d.pos}
	r, x := t.takeExt()
	x.present, x.end, x.reach, x.far = d.present, end, memoNoReach, uint32(d.far)
	if d.examined {
		x.reach = uint32(d.reach)
	}
	form := uint64(memoExpNone)
	if len(d.exps) == 1 {
		form, x.exp = memoExpInline, d.exps[0]
	}
	c.data = ref | memoExtended | uint64(r) | form<<memoFormAt
	if len(d.exps) > 1 {
		e.setExpectedExt(x.far, d.exps)
	}
	if !d.recs.None() {
		e.setRecs(d.recs)
	}
	if len(k.env) != 0 || packed == memoWideKey {
		e.setKeyExt(k, packed)
	}
	if t.holds != nil {
		t.holds.hold(d.recs)
		t.holds.holdKey(k.env)
	}
}

// growSlots returns the slot array slots grown to hold slot i, and the number of slots it added, by
// which the memory of the array is charged: by its length, not its capacity, which a pooled parser
// keeps. The capacity doubles, but not past positions, the slots of the whole input when the parse has
// it (Parser.memoPositions), which no slot of the parse passes. It does not start there: a parse that
// memoizes only near the start of a long input would hold a slot for every offset of it.
func growSlots(slots []uint64, i, positions int) ([]uint64, int) {
	n := i + 1
	added := n - len(slots)
	if n <= cap(slots) {
		return slots[:n], added
	}
	c := max(2*cap(slots), n, 64)
	if positions > 0 {
		c = min(c, max(positions, n))
	}
	grown := make([]uint64, n, c)
	copy(grown, slots)
	return grown, added
}

// prune discards the entries of the first k slots of a table of no Document, and raises base by k. The bytes of
// the slots are returned; the entries go to the free lists, whose reuse is not charged again.
//
// The slots that stay are not moved: slots begins after those dropped, which are cleared and wait in front. Once
// at least as many wait there as stay, the ones that stay move to the start of the array, so that the storage is
// used again. Each slot dropped pays for the move of at most one. All prunes together so take at most a constant
// times the positions and the entries that they drop. prune returns its steps, the slots and entries that it
// went over, for the tests of that bound.
func (t *memoTable[V]) prune(k int) (steps int) {
	n := min(k, len(t.slots))
	for i, link := range t.slots[:n] {
		steps++
		for c := t.cellOf(link); c != nil; c = t.cellOf(link) {
			r := memoRef(link & memoRefMask)
			link = c.key
			t.retire(c, r)
			steps++
		}
		t.slots[i] = 0
	}
	t.slotBytes -= min(t.slotBytes, uint64(n)*memoSlotBytes)
	front, rest := len(t.front)+n, t.slots[n:]
	if front >= len(rest) {
		steps += len(rest)
		all := t.front[:cap(t.front)]
		copy(all, rest)
		clear(rest)
		t.front, t.slots = all[:0], all[:len(rest)]
	} else {
		t.front, t.slots = t.front[:front], rest
	}
	steps += pruneIndexes(&t.index, &t.indexBytes, &t.indexRoom, t.base, t.base+k)
	t.base += k
	return steps
}

// memoEdit is an edit as the table sees it: the positions [start, end) are replaced by end-start+delta
// positions, and the values of the entries after them move by shift.
type memoEdit struct {
	start, end, delta int
	shift             int32
}

// splice applies the edit ed, the gen-th of the Document, to the table (memo.splice). The entries at the
// positions it replaced, from its start to its end, both included, account for it at once: each takes
// the edits before it (advance), and then stays, if it examined only input before the edit, moves by its
// delta, if it examined only input after it, or goes, as one does that lags behind too many edits, this
// one included (memoLagged), which a lookup after the edit would miss. A deletion brings the entries that
// stay and those that move to one position, where one entry of each key stays (joinCopies). The slots of the
// positions after it follow them (docSlots.edit), and every other entry takes the edit when a lookup finds
// it. The hash indexes of the chains are dropped, since positions move.
func (t *memoTable[V]) splice(ed memoEdit, gen int, advance func(e memoHit[V]) bool) {
	t.dropIndexes()
	// The entries that stay at the start, and those that follow the replaced input. No chain holds them
	// until they are linked again, and the link of each names its own cell until then.
	var stay, moved []*memoCell
	t.doc.take(ed.start, ed.end, func(pos int, link uint64) {
		for link&memoRefMask != 0 {
			e := memoHit[V]{t, t.cellOf(link), memoRef(link & memoRefMask), pos}
			link = e.c.key
			switch {
			case memoLagged(e.c, uint32(gen)) || int(e.vgen()) != gen-1 && !advance(e):
				t.retire(e.c, e.r)
			case e.examined() <= ed.start:
				e.advance(gen, 0)
				setLink(&e.c.key, e.r)
				stay = append(stay, e.c)
			case pos == ed.end && !e.before() && e.movable():
				e.advance(gen, ed.shift)
				setLink(&e.c.key, e.r)
				moved = append(moved, e.c)
			default:
				t.retire(e.c, e.r)
			}
		}
	})
	if ed.start < ed.end && ed.end+ed.delta == ed.start {
		t.joinCopies(stay, moved)
	}
	t.doc.edit(ed.start, ed.end, ed.delta)
	link := func(pos int, cells []*memoCell) {
		for _, c := range cells {
			if c != nil {
				head := t.doc.need(pos, t.doc.n)
				r := c.key & memoRefMask
				setLink(&c.key, memoRef(*head))
				*head = r
			}
		}
	}
	link(ed.start, stay)
	link(ed.end+ed.delta, moved)
}

// joinCopies leaves one of each two entries of one key that a deletion brings to one position, one of
// stay, from before the deleted input, and one of moved, from after it, and sets the element of the other
// to nil (memo.splice). The link of each cell names the cell itself. Neither entry examined any input, so
// both hold the same result, which no growth in progress is part of, and the one that stays answers every
// call that either answers: the one that was computed outside a lookahead if only one was, and otherwise the
// one of moved, with the union of the present sets, as when a store joins with the entry of its key (stays).
func (t *memoTable[V]) joinCopies(stay, moved []*memoCell) {
	hit := func(c *memoCell) memoHit[V] { return memoHit[V]{t: t, c: c, r: memoRef(c.key & memoRefMask)} }
	same := func(x, y *memoCell) bool {
		k := hit(x).key()
		k.ident = true
		return t.matches(y, &k, k.packed())
	}
	joinPairs(stay, moved, t.hash, same, func(i, j int) {
		keep, drop := moved[j], &stay[i]
		if hit(keep).silent() && !hit(*drop).silent() {
			keep, drop = stay[i], &moved[j]
		}
		hit(keep).setPresent(hit(keep).present() | hit(*drop).present())
		t.retire(*drop, hit(*drop).r)
		*drop = nil
	})
}

// each passes every entry to f in the order of the positions.
func (t *memoTable[V]) each(f func(e memoHit[V])) {
	eachSlot(t.slots, t.doc, func(i int, link uint64) {
		for link&memoRefMask != 0 {
			e := memoHit[V]{t, t.cellOf(link), memoRef(link & memoRefMask), t.base + i}
			link = e.c.key
			f(e)
		}
	})
}

// counts returns the numbers of the entries of the table and of its retired cells.
func (t *memoTable[V]) counts() (live, retired int) {
	t.each(func(memoHit[V]) { live++ })
	for _, r := range t.free {
		for ; r != 0; retired++ {
			r = memoRef(t.cells.at(r).key & memoRefMask)
		}
	}
	return live, retired
}

// lines returns the lines of the report of SetMemoReport for the entries of the table: per position,
// its chain in order, with the number of Document edits each entry accounts for.
func (t *memoTable[V]) lines() []string {
	var out []string
	t.each(func(e memoHit[V]) {
		k := e.key()
		out = append(out, fmt.Sprintf("entry %d: rule %d min %d env %v ok %t end %d silent %t far %d expected %v errs %d vgen %d present %d\n",
			e.pos, k.rule, k.min, k.env, e.ok(), e.end(), e.silent(), e.far(), e.exps(), e.recs().len(), e.vgen(), e.present()))
	})
	return out
}
