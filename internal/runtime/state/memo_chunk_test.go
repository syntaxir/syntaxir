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
// trials is the chunk's own size. The first chunk is at most the 36,864 bytes of a 256-entry chunk of
// 144-byte entries, which the table charged before the chunks grew.
func TestMemoChunkIsAllocatedExactly(t *testing.T) {
	const chunks, trials = 16, 5
	if memoChunkBytesAt(0) > 36864 {
		t.Fatalf("the first chunk is charged %d bytes, more than 36864", memoChunkBytesAt(0))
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
			t.Fatalf("chunk %d of %d entries of %d bytes is allocated as %d bytes, charged as %d", i, memoChunkEntriesAt(i), memoBytes, least, want)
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
