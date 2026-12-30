package state

import (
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
	if s.bytes() != 0 || s.used() != 0 {
		t.Fatalf("an empty slab counts %d bytes in %d chunks", s.bytes(), s.used())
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
		if s.bytes() != want || s.used() != len(s.chunks) {
			t.Fatalf("%d records count %d bytes in %d chunks, the %d chunks hold %d", i+1, s.bytes(), s.used(), len(s.chunks), want)
		}
	}
	for i, c := range s.chunks {
		if len(c) != memoChunkLen(i) {
			t.Fatalf("chunk %d has %d records, want %d", i, len(c), memoChunkLen(i))
		}
	}
}
