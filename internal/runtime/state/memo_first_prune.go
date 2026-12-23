package state

import "unsafe"

// prune drops the record of the calls before pos, where a reader parse prunes its memo below a
// commit point (pruneBelow): no evaluation calls a rule there again, and the memo stores nothing
// there, so the record need not know those calls. The dense set drops its words below the word of
// the unit before pos and indexes the rest from there; the sparse record drops, per rule, the pages of the regions
// before the region of pos and reuses them. The count of the record falls by what it dropped, so
// that it bounds the window of the parse and not the input before it.
func (f *firstCalls) prune(pos int) {
	// The dense set keeps the word of the unit before pos, which a read below the commit point may
	// still reach, though no call does.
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
