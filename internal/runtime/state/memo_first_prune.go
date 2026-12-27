package state

import "unsafe"

// dropBefore drops the record of the calls before pos, where a reader parse prunes its memo below a
// commit point (pruneBelow): an evaluation calls a rule there again only at the position of an
// anchor, whose first anchor took the calls there and records the later ones (Parser.firstCall), so
// the record need not know those calls. The dense set drops its words below the word of
// the unit before pos and indexes the rest from there; the sparse record drops, per rule, the pages of the regions
// before the region of pos and reuses them. The count of the record falls by what it dropped, so
// that it bounds the window of the parse and not the input before it.
func (f *firstCalls) dropBefore(pos int) {
	// The dense set keeps the word of the unit before pos, though no call reaches it.
	if k := (max(pos-1, 0)*f.stride)>>6 - f.wordBase; k > 0 {
		n := copy(f.seen, f.seen[min(k, len(f.seen)):])
		clear(f.seen[n:])
		f.seen = f.seen[:n]
		f.wordBase += k
	}
	at := pos >> 10
	for i := range f.pages {
		dir := &f.pages[i]
		if at <= dir.base {
			continue
		}
		k := min(at-dir.base, len(dir.pages))
		for _, page := range dir.pages[:k] {
			if page != nil {
				f.bitPages.free = append(f.bitPages.free, page)
				f.pageBytes -= uint64(unsafe.Sizeof(*page))
			}
		}
		f.pageBytes -= uint64(k) * uint64(unsafe.Sizeof((*[16]uint64)(nil)))
		n := copy(dir.pages, dir.pages[k:])
		clear(dir.pages[n:])
		dir.pages = dir.pages[:n]
		dir.base = at
		if dir.at < at {
			dir.last = nil
		}
	}
}

// calledAt adds to the bits first, indexed by the seen index of a rule, the rules called at pos that
// the record holds, and returns them: an anchor at pos takes them before the record is pruned past it
// (pruneBelow). The record still holds every position from the commit point of its last prune.
func (f *firstCalls) calledAt(pos int, first []uint64) []uint64 {
	for r := 0; r < f.stride; r++ {
		if !f.called(pos, r) {
			continue
		}
		w := r >> 6
		if w >= len(first) {
			first = append(first, make([]uint64, w+1-len(first))...)
		}
		first[w] |= 1 << (r & 63)
	}
	return first
}

// called reports whether the record holds a call of rule number r at pos.
func (f *firstCalls) called(pos, r int) bool {
	if sparseMemo && f.sparse {
		if r >= len(f.pages) {
			return false
		}
		dir := &f.pages[r]
		k := pos>>10 - dir.base
		if k < 0 || k >= len(dir.pages) || dir.pages[k] == nil {
			return false
		}
		return dir.pages[k][(pos>>6)&15]&(1<<(pos&63)) != 0
	}
	i := pos*f.stride + r
	w := i>>6 - f.wordBase
	return w >= 0 && w < len(f.seen) && f.seen[w]&(1<<(i&63)) != 0
}
