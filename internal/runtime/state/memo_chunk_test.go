package state

import (
	"runtime"
	"testing"
)

// TestMemoChunkIsAllocatedExactly checks that each chunk of the memo table takes exactly the bytes the
// memory limit charges for it: for every chunk i, including the ones past the table, the bytes the
// allocator takes for make([]MemoEntry, memoChunkEntriesAt(i)) are memoChunkBytesAt(i). The allocator's
// size is measured from TotalAlloc, not assumed: a request up to 32 KiB is rounded to its size class,
// and a larger one to whole pages, so a change of the entry size or the chunk counts shows here as an
// undercount or an overcount. Background allocations only add to the count, so the least of several
// trials is the chunk's own size.
//
// The table depends on the Go 1.27 allocator: the size classes of runtime/sizeclasses.go and the 8-byte malloc
// header that a pointer-holding object above 512 bytes carries. Both are in the measured sizes, so a toolchain
// that changes either fails this test, and the table is then regenerated from the measurement, not edited by hand.
// The first chunk is 80 bytes, one 72-byte entry in its size class. The bound below is the 36,864 bytes of the
// 256-entry first chunk that the table charged before the chunks grew, so a return to large first chunks fails it.
func TestMemoChunkIsAllocatedExactly(t *testing.T) {
	const chunks, trials = 16, 5
	if memoChunkBytesAt(0) > 36864 {
		t.Fatalf("the first chunk is charged %d bytes, more than 36864 (see the size classes in runtime/sizeclasses.go)", memoChunkBytesAt(0))
	}
	for i := range len(memoChunkBytes) + 1 {
		want := memoChunkBytesAt(i)
		least := ^uint64(0)
		for range trials {
			keep := make([][]MemoEntry, 0, chunks)
			var m0, m1 runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&m0)
			for range chunks {
				keep = append(keep, make([]MemoEntry, memoChunkEntriesAt(i)))
			}
			runtime.ReadMemStats(&m1)
			runtime.KeepAlive(keep)
			if got := (m1.TotalAlloc - m0.TotalAlloc) / chunks; got < least {
				least = got
			}
		}
		if least != want {
			t.Fatalf("chunk %d of %d entries of %d bytes is allocated as %d bytes, charged as %d; check the size classes in runtime/sizeclasses.go and the malloc header of the toolchain", i, memoChunkEntriesAt(i), memoBytes, least, want)
		}
	}
	for i := range len(memoChunkBytes) + 1 {
		if got, want := leastChunkBytes[memoExt](i, trials), memoExtChunkBytes[min(i, len(memoExtChunkBytes)-1)]; got != want {
			t.Fatalf("chunk %d of %d records of edits is allocated as %d bytes, charged as %d", i, memoChunkEntriesAt(i), got, want)
		}
		if got, want := leastChunkBytes[memoRare](i, trials), memoRareChunkBytes[min(i, len(memoRareChunkBytes)-1)]; got != want {
			t.Fatalf("chunk %d of %d rare parts is allocated as %d bytes, charged as %d", i, memoChunkEntriesAt(i), got, want)
		}
	}
	var sum uint64
	for n := range len(memoChunkBytes) + 3 {
		if got := memoChunksCharged(n); got != sum {
			t.Fatalf("memoChunksCharged(%d) = %d, the chunks sum to %d", n, got, sum)
		}
		sum += memoChunkBytesAt(n)
	}
}

// leastChunkBytes returns the least of trials measurements of the bytes that the allocator takes for a
// chunk i of records of type T, of memoChunkEntriesAt(i) records.
func leastChunkBytes[T any](i, trials int) uint64 {
	const chunks = 16
	least := ^uint64(0)
	for range trials {
		keep := make([][]T, 0, chunks)
		var m0, m1 runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m0)
		for range chunks {
			keep = append(keep, make([]T, memoChunkEntriesAt(i)))
		}
		runtime.ReadMemStats(&m1)
		runtime.KeepAlive(keep)
		least = min(least, (m1.TotalAlloc-m0.TotalAlloc)/chunks)
	}
	return least
}
