package state

import (
	"math/rand/v2"
	"testing"
	"unsafe"
)

// TestMemoChunkIsCountedByItsRecords checks what the memory limit counts for the records of the memo
// table: the records of the chunks in use at the size of a record, whatever the allocator rounds a chunk
// to. It takes records one at a time across the chunks that double and the first that no longer do, and
// after each compares the count with the chunks that the slab holds, and the reference with the record.
// The bound on the first chunk is the 36,864 bytes of a first chunk of 256 entries, which a small parse
// paid before the chunks grew.
func TestMemoChunkIsCountedByItsRecords(t *testing.T) {
	var s memoSlab[memoCell]
	size := uint64(unsafe.Sizeof(memoCell{}))
	if s.bytes() != 0 || s.inUse != 0 {
		t.Fatalf("an empty slab counts %d bytes in %d chunks", s.bytes(), s.inUse)
	}
	seen, last := map[*memoCell]bool{}, memoRef(0)
	for i := range 3 << memoChunkMaxLog {
		r, c := s.take()
		if r <= last || seen[c] || s.at(r) != c {
			t.Fatalf("record %d has the reference %d after %d, was given before: %v, and is at its reference: %v", i, r, last, seen[c], s.at(r) == c)
		}
		seen[c], last = true, r
		if i == 0 && s.bytes() > 36864 {
			t.Fatalf("the first chunk counts %d bytes, more than 36864", s.bytes())
		}
		var want uint64
		for _, c := range s.chunks {
			want += uint64(len(c)) * size
		}
		if s.bytes() != want || s.inUse != len(s.chunks) {
			t.Fatalf("%d records count %d bytes in %d chunks, the %d chunks hold %d", i+1, s.bytes(), s.inUse, len(s.chunks), want)
		}
	}
	for i, c := range s.chunks {
		if len(c) != memoChunkLen(i) {
			t.Fatalf("chunk %d has %d records, want %d", i, len(c), memoChunkLen(i))
		}
	}
}

// TestMemoCellsAreCountedByTheirRecords checks the same for the cells, whose blocks are of two kinds: the
// reference of a record names its cell, and its value exactly if it was taken for an entry with one, and the
// count is that of the cells and of the values beside those of the second kind.
func TestMemoCellsAreCountedByTheirRecords(t *testing.T) {
	var s memoCells[*int]
	if s.bytes() != 0 {
		t.Fatalf("an empty slab counts %d bytes", s.bytes())
	}
	rng := rand.New(rand.NewPCG(16, 8))
	refs, cells, values := map[memoRef]bool{0: true}, map[*memoCell]bool{}, map[**int]bool{}
	for i := range 6 << memoChunkMaxLog {
		kind := rng.IntN(2)
		r, c := s.take(kind)
		vals := s.vals[r>>memoBlockLog]
		if refs[r] || cells[c] || s.at(r) != c || (vals != nil) != (kind == 1) {
			t.Fatalf("record %d of the kind %d has the reference %d, which was given before: %v, names its cell: %v, and has a value: %v", i, kind, r, refs[r], s.at(r) == c, vals != nil)
		}
		refs[r], cells[c] = true, true
		if kind == 1 {
			v := &vals[r&(memoBlockLen-1)]
			if values[v] {
				t.Fatalf("the value of record %d is that of an earlier one", i)
			}
			values[v] = true
		}
		var want uint64
		for kind, size := range []uint64{uint64(unsafe.Sizeof(memoCell{})), uint64(unsafe.Sizeof(memoCell{})) + ptrBytes} {
			for _, c := range s.kinds[kind].cells {
				want += uint64(len(c)) * size
			}
		}
		if s.bytes() != want || s.reserved() != want+s.directory() {
			t.Fatalf("%d records count %d bytes and %d with their lists, the chunks hold %d", i+1, s.bytes(), s.reserved(), want)
		}
	}
	for kind := range s.kinds {
		for i, c := range s.kinds[kind].cells {
			if len(c) != memoChunkLen(i) {
				t.Fatalf("chunk %d of the kind %d has %d records, want %d", i, kind, len(c), memoChunkLen(i))
			}
		}
	}
}
