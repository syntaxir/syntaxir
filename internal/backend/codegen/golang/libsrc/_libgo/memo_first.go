package libgo

import (
	"math"
	"unsafe"
)

// firstCalls is the record of the calls of memoized rules that a parse defers (seen.first): the
// (position, rule) pairs called once, and per rule how often its calls repeat at a position. A rule
// whose calls repeat often is memoized on its first call from then on (eager).
type firstCalls struct {
	// seen is a bit set of the (position, rule) pairs called once, with stride bits per position;
	// seen[0] is the word wordBase of the set, the words before it dropped (dropBefore).
	seen     []uint64
	wordBase int
	stride   int
	// sparse selects, once per parse from the rule count and the input length in bytes, which index
	// the record, a page of 1,024 offsets per rule and visited region instead of the dense bit set.
	sparse   bool
	pages    []seenRulePages
	bitPages seenPageArena
	// calls counts, per rule, the calls and the repeated calls at a position.
	calls []seenCalls
	// pageBytes counts the bytes of the page directories and pages the parse has taken into use;
	// the bit set, the call counters and the directory table count by their length (chargedBytes).
	pageBytes uint64
}

// seenRulePages caches the last visited page beside its directory. Most calls
// of a rule stay within one region, avoiding a second dependent pointer lookup.
type seenRulePages struct {
	// pages are the pages of the regions from base on; the regions before base were dropped (dropBefore).
	pages []*[16]uint64
	base  int
	last  *[16]uint64
	at    int
}

// seenCalls counts the calls of a rule and the calls that repeated one at its position.
type seenCalls struct {
	calls, repeats int32
	eager          bool
}

// first records a call of rule number r at pos and reports whether its memoization is deferred: it
// is the first call there, and repeated calls of the rule have been rare so far. It charges nothing:
// deferring the memoization of a call changes none of the units that the call charges, and the
// record grows to the positions and rules of counted calls.
func (f *firstCalls) first(pos, r int) bool {
	if len(f.calls) != f.stride {
		f.startCalls()
	}
	c := &f.calls[r]
	if c.eager {
		return false
	}
	c.call()
	var first bool
	if sparseMemo && f.sparse {
		page := f.cachedSeenPage(pos, r)
		if page == nil {
			page = f.sparsePage(pos, r)
		}
		first = markSeenPage(page, pos)
	} else {
		first = f.markSeen(pos, r)
	}
	if first {
		return true
	}
	c.repeat()
	return false
}

// call counts a call of the rule. It discounts old observations before the compact counters can
// wrap: eager mode is sticky, and the estimator only chooses when to enter it.
func (c *seenCalls) call() {
	calls := uint32(c.calls) + 1
	if calls&(1<<31) != 0 {
		calls >>= 1
		c.repeats >>= 1
	}
	c.calls = int32(calls)
}

// repeat counts a call that repeated one of the rule at its position, and makes the rule eager once
// repeats are frequent: deferring costs an extra evaluation for each position where the rule is called
// again, and saves a memo entry for each position where it is not. Evaluations cost several entries.
func (c *seenCalls) repeat() {
	c.repeats++
	if c.repeats > c.calls>>4 {
		c.eager = true
	}
}

// firstNew is the part of first for a call that is the first at its position where the record has the
// storage for it: it records the call and reports true. Otherwise it changes nothing that first would
// not find or make again, and reports false; first then decides the call. The storage is there when the
// counters are (their length is 0 or the number of the rules), when the counter is below the value that
// first rescales, and when the bit set or, in a sparse record, the last visited page of the rule holds
// the position.
func (f *firstCalls) firstNew(pos, r int) bool {
	if r >= len(f.calls) {
		return false
	}
	c := &f.calls[r]
	if c.eager || c.calls == math.MaxInt32 {
		return false
	}
	if sparseMemo && f.sparse {
		page := f.cachedSeenPage(pos, r)
		if page == nil || !markSeenPage(page, pos) {
			return false
		}
	} else {
		i := pos*f.stride + r
		w, b := i>>6-f.wordBase, uint64(1)<<(i&63)
		if w >= len(f.seen) || f.seen[w]&b != 0 {
			return false
		}
		f.seen[w] |= b
	}
	c.calls++
	return true
}

// startCalls gives every rule a call counter, reusing the storage of an earlier parse.
func (f *firstCalls) startCalls() {
	if cap(f.calls) >= f.stride {
		f.calls = f.calls[:f.stride] // reset left every counter in the capacity zero
		return
	}
	f.calls = make([]seenCalls, f.stride)
}

// markSeen records a call of rule number r at pos in the dense bit set and reports whether it is
// the first.
func (f *firstCalls) markSeen(pos, r int) bool {
	i := pos*f.stride + r
	// No call is below the dropped words: a reader parse drops them below the unit before its
	// commit point, below which the anchors record its calls (Parser.firstCall in the engine).
	w, b := i>>6-f.wordBase, uint64(1)<<(i&63)
	if w >= len(f.seen) {
		f.seen = append(f.seen, make([]uint64, max(w+1-len(f.seen), len(f.seen), 64))...)
	}
	if f.seen[w]&b != 0 {
		return false
	}
	f.seen[w] |= b
	return true
}

// markSparseSeen records a call of rule number r at pos in the pages of the visited regions and
// reports whether it is the first.
func (f *firstCalls) markSparseSeen(pos, r int) bool {
	page := f.cachedSeenPage(pos, r)
	if page == nil {
		page = f.sparsePage(pos, r)
	}
	return markSeenPage(page, pos)
}

// cachedSeenPage and markSeenPage inline into first. Keeping allocation
// separate avoids another function call when a rule remains in its last page.
func (f *firstCalls) cachedSeenPage(pos, r int) *[16]uint64 {
	if r < len(f.pages) {
		dir := &f.pages[r]
		if dir.at == pos>>10 {
			return dir.last
		}
	}
	return nil
}

func markSeenPage(page *[16]uint64, pos int) bool {
	w, b := (pos>>6)&15, uint64(1)<<(pos&63)
	first := page[w]&b == 0
	page[w] |= b
	return first
}

// sparsePage handles directory growth and page allocation off the hot path.
func (f *firstCalls) sparsePage(pos, r int) *[16]uint64 {
	if len(f.pages) != f.stride {
		f.startPages()
	}
	dir := &f.pages[r]
	at := pos >> 10
	page := dir.last
	if page == nil || dir.at != at {
		// No call is below the dropped regions, as for the dense set (markSeen).
		k := at - dir.base
		pages := dir.pages
		if k >= len(pages) {
			f.pageBytes += uint64(k+1-len(pages)) * uint64(unsafe.Sizeof((*[16]uint64)(nil)))
			if k < cap(pages) {
				pages = pages[:k+1]
			} else {
				grown := make([]*[16]uint64, k+1, max(k+1, 2*cap(pages), 4))
				copy(grown, pages)
				pages = grown
			}
			dir.pages = pages
		}
		page = pages[k]
		if page == nil {
			page = f.bitPages.alloc()
			f.pageBytes += uint64(unsafe.Sizeof(*page))
			pages[k] = page
		}
		dir.last, dir.at = page, at
	}
	return page
}

// startPages gives every rule an empty page directory, reusing the storage of an earlier parse.
func (f *firstCalls) startPages() {
	if cap(f.pages) < f.stride {
		f.pages = make([]seenRulePages, f.stride)
		return
	}
	// reset left every directory in the capacity empty.
	f.pages = f.pages[:f.stride]
}

// chargedBytes returns the memory count of the record (budget_memory.go): the bit set, the call
// counters and the directory table by their length, and the directories and pages taken into use.
// They are counted from the state that first already keeps, so that it stays inlinable, and they
// do not depend on what an earlier parse left (reset).
func (f *firstCalls) chargedBytes() uint64 {
	return f.pageBytes + uint64(len(f.seen))*8 + uint64(len(f.calls))*uint64(unsafe.Sizeof(seenCalls{})) +
		uint64(len(f.pages))*uint64(unsafe.Sizeof(seenRulePages{}))
}

// reset empties the record for another parse, keeping of its storage what fits the budget b: the
// bit set, the call counters and the sparse record (its directories and complete arena chunks) are
// each kept whole or dropped, decided before they are cleared (keepBudget), and a kept one is cleared
// only where the parse used it. The lengths that chargedBytes counts start from zero.
func (f *firstCalls) reset(b *keepBudget) {
	if b.keep(uint64(cap(f.seen)) * 8) {
		clear(f.seen)
		f.seen = f.seen[:0]
	} else {
		f.seen = nil
	}
	if b.keep(uint64(cap(f.calls)) * uint64(unsafe.Sizeof(seenCalls{}))) {
		clear(f.calls)
		f.calls = f.calls[:0]
	} else {
		f.calls = nil
	}
	f.pageBytes, f.wordBase = 0, 0
	f.stride, f.sparse = 0, false
	if !b.keep(f.sparseBytes()) {
		f.pages, f.bitPages = nil, seenPageArena{}
		return
	}
	for i := range f.pages {
		dir := &f.pages[i]
		clear(dir.pages)
		dir.pages = dir.pages[:0] // the length of a directory is the parse's own
		dir.last, dir.at, dir.base = nil, 0, 0
	}
	f.pages = f.pages[:0]
	f.bitPages.reset()
}

// sparseBytes returns the bytes of the backing of the sparse record: the directory table, the
// directories and the arena of pages, by their capacity.
func (f *firstCalls) sparseBytes() uint64 {
	n := uint64(cap(f.pages)) * uint64(unsafe.Sizeof(seenRulePages{}))
	for _, dir := range f.pages[:cap(f.pages)] {
		n += uint64(cap(dir.pages)) * ptrBytes
	}
	return n + uint64(cap(f.bitPages.chunks))*ptrBytes + uint64(len(f.bitPages.chunks))*uint64(unsafe.Sizeof([64][16]uint64{}))
}

// seenPageArena batches stable bit pages without one allocation per page. The pages that a parse
// dropped (dropBefore) are reused before new ones.
type seenPageArena struct {
	chunks []*[64][16]uint64
	n      int
	free   []*[16]uint64
}

func (a *seenPageArena) alloc() *[16]uint64 {
	if k := len(a.free); k > 0 {
		page := a.free[k-1]
		a.free = a.free[:k-1]
		*page = [16]uint64{}
		return page
	}
	c := a.n / 64
	if c == len(a.chunks) {
		a.chunks = append(a.chunks, new([64][16]uint64))
	}
	page := &a.chunks[c][a.n%64]
	a.n++
	return page
}

func (a *seenPageArena) reset() {
	for i := 0; i < a.n; i++ {
		a.chunks[i/64][i%64] = [16]uint64{}
	}
	a.n = 0
	clear(a.free)
	a.free = a.free[:0]
}
