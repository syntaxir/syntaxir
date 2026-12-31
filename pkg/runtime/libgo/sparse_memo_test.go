package libgo

import (
	"testing"
	"unsafe"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// sparseMemoRecord records a call in the sparse form for more than 64 rules and in the dense form
// otherwise, and reports whether it is the first.
func sparseMemoRecord(memo *firstCalls, pos, r int) bool {
	if memo.stride > 64 {
		return memo.markSparseSeen(pos, r)
	}
	return memo.markSeen(pos, r)
}

func TestSparseMemoBoundariesAndReset(t *testing.T) {
	memo := firstCalls{}
	for _, stride := range []int{63, 64, 65, 128, 175, 65, 64} {
		memo.stride = stride
		positions := []int{0, 1, 63, 64, 1023, 1024, 1025, 65535}
		for _, pos := range positions {
			for _, r := range []int{0, stride - 1} {
				if !sparseMemoRecord(&memo, pos, r) || sparseMemoRecord(&memo, pos, r) {
					t.Fatalf("stride=%d pos=%d rule=%d: first/repeated mismatch", stride, pos, r)
				}
			}
		}
		for i := len(positions) - 1; i >= 0; i-- {
			if sparseMemoRecord(&memo, positions[i], stride-1) {
				t.Fatal("returning to an earlier page lost its bit")
			}
		}
		if stride > 64 && len(memo.seen) != 0 {
			t.Fatal("sparse path allocated the dense bitset")
		}
		memo.reset(fullKeep())
		for _, dir := range memo.pages[:cap(memo.pages)] {
			if dir.last != nil || len(dir.pages) != 0 {
				t.Fatal("cached page pointer or directory length survived reset")
			}
		}
		if memo.bitPages.n != 0 {
			t.Fatal("allocated page count survived reset")
		}
		memo.stride = stride
		for _, pos := range positions {
			for _, r := range []int{0, stride - 1} {
				if !sparseMemoRecord(&memo, pos, r) {
					t.Fatalf("stride=%d pos=%d rule=%d: stale bit survived reset", stride, pos, r)
				}
			}
		}
		memo.reset(fullKeep())
	}
}

func TestSparseMemoStrideChanges(t *testing.T) {
	memo := firstCalls{}
	for _, stride := range []int{175, 65, 64, 128, 175} {
		memo.stride = stride
		if !sparseMemoRecord(&memo, 1024, stride-1) || sparseMemoRecord(&memo, 1024, stride-1) {
			t.Fatal("stride change reused a stale bit")
		}
		memo.reset(fullKeep())
	}
}

// The pages of one rule beyond the keep budget are dropped by reset, as its directories are.
func TestSparseMemoPagesBound(t *testing.T) {
	memo := firstCalls{stride: 65}
	for i := 0; i <= scratchKeepBytes/(16*8); i++ {
		memo.markSparseSeen(i*1024, 0)
	}
	memo.reset(fullKeep())
	if memo.pages != nil || memo.bitPages.chunks != nil {
		t.Fatal("oversized pages retained")
	}
}

// fullKeep returns the whole keep budget of a parser that ends its parse.
func fullKeep() *keepBudget {
	b := newKeepBudget()
	return &b
}

func TestSparseMemoPoolReuse(t *testing.T) {
	needsScratchPools(t)
	for _, typed := range []bool{false, true} {
		p := &Parser{memo: nodeMemo{firstCalls: firstCalls{stride: 65, sparse: true}}, deferMemo: true}
		r := &Rule{Seen: 64}
		p.Pos = 1024
		if !p.FirstCall(r) || p.FirstCall(r) {
			t.Fatal("first/repeated mismatch")
		}
		if typed {
			q := &TParser{Parser: p}
			q.recycle()
		} else {
			p.release()
			for _, dir := range p.memo.pages {
				if dir.last != nil {
					t.Fatal("released parser retains cached page")
				}
				for _, page := range dir.pages {
					if page != nil {
						t.Fatal("released parser retains page pointers")
					}
				}
			}
			for _, c := range p.memo.calls {
				if c != (seenCalls{}) {
					t.Fatal("released parser retains eager decisions")
				}
			}
			continue
		}
		p.memo.stride, p.memo.sparse, p.Pos, p.deferMemo = 65, true, 1024, true
		if !p.FirstCall(r) {
			t.Fatal("page bit or eager decision survived pool reset")
		}
	}
}

func TestSparseMemoScratchBounds(t *testing.T) {
	const words = scratchKeepBytes / 8
	dense := &TParser{Parser: &Parser{n: 4 << 20, memo: nodeMemo{firstCalls: firstCalls{seen: make([]uint64, 0, words+1)}}}}
	dense.recycle()
	if dense.memo.seen != nil {
		t.Fatal("typed pool retained oversized dense seen scratch")
	}
	pageDir := uint64(unsafe.Sizeof(seenRulePages{}))
	for _, memo := range []firstCalls{
		{pages: make([]seenRulePages, 0, scratchKeepBytes/pageDir+1)},
		{pages: make([]seenRulePages, 0, scratchKeepBytes/pageDir), bitPages: seenPageArena{chunks: []*[64][16]uint64{new([64][16]uint64)}}},
		{pages: []seenRulePages{{pages: make([]*[16]uint64, 0, words+1)}}},
	} {
		memo.reset(fullKeep())
		if memo.pages != nil || memo.bitPages.chunks != nil {
			t.Fatal("oversized sparse scratch retained")
		}
	}
}

// A typed parser keeps the sparse record when its backing, counted whole with the unused capacity of
// its directories, fits the keep budget, emptied for the next parse and reused by it, and drops it
// uncleared when it is one byte over.
func TestSparseMemoTypedRetention(t *testing.T) {
	for _, extra := range []uint64{0, 1} {
		chunk := new([64][16]uint64)
		chunk[0][0] = 1
		pages := make([]seenRulePages, 65)
		fixed := 65*uint64(unsafe.Sizeof(seenRulePages{})) + ptrBytes + uint64(unsafe.Sizeof([64][16]uint64{})) +
			uint64(unsafe.Sizeof(seenCalls{}))
		directory := make([]*[16]uint64, 1, (scratchKeepBytes-fixed)/ptrBytes)
		directory[0] = &chunk[0]
		pages[0] = seenRulePages{pages: directory, last: directory[0], at: 1}
		memo := firstCalls{
			pages:    pages,
			bitPages: seenPageArena{chunks: []*[64][16]uint64{chunk}, n: 1},
			calls:    []seenCalls{{calls: 1, repeats: 1, eager: true}},
		}
		if got := memo.sparseBytes() + uint64(unsafe.Sizeof(seenCalls{})); got > scratchKeepBytes {
			t.Fatalf("the record takes %d bytes, over the budget", got)
		}
		b := keepBudget{left: memo.sparseBytes() + uint64(unsafe.Sizeof(seenCalls{})) - extra}
		memo.reset(&b)
		if extra == 1 {
			if memo.pages != nil || memo.bitPages.chunks != nil {
				t.Fatal("sparse backing above the budget was retained")
			}
			if chunk[0][0] != 1 {
				t.Fatal("sparse backing dropped over the budget was cleared")
			}
			continue
		}
		if cap(memo.pages) != 65 || len(memo.bitPages.chunks) != 1 || b.left != 0 {
			t.Fatal("sparse backing at the budget was discarded")
		}
		dir := memo.pages[:1][0]
		// A directory keeps its storage but starts the next parse empty, so that the charges of growing
		// it are the parse's own.
		if dir.last != nil || dir.at != 0 || len(dir.pages) != 0 || dir.pages[:1][0] != nil || chunk[0][0] != 0 || memo.bitPages.n != 0 || memo.calls[:1][0] != (seenCalls{}) {
			t.Fatal("retained sparse scratch preserved first-call state")
		}
		p := &Parser{memo: nodeMemo{firstCalls: memo}, n: 1 << 20}
		p.memo.stride, p.memo.sparse, p.Pos, p.deferMemo = 65, true, 0, true
		if !p.FirstCall(&Rule{Seen: 0}) || p.FirstCall(&Rule{Seen: 0}) {
			t.Fatal("retained sparse scratch changed first/repeated decisions")
		}
		if p.memo.bitPages.chunks[0] != chunk || p.memo.pages[0].pages[0] != &chunk[0] {
			t.Fatal("retained sparse scratch was not reused")
		}
	}
}

func TestSparseMemoTypedAbsoluteRetentionBound(t *testing.T) {
	p := &TParser{Parser: &Parser{n: int(^uint(0) >> 1), memo: nodeMemo{firstCalls: firstCalls{
		pages: []seenRulePages{{pages: make([]*[16]uint64, 0, scratchKeepBytes/ptrBytes)}},
	}}}}
	p.recycle()
	if p.memo.pages != nil || p.memo.bitPages.chunks != nil {
		t.Fatal("maximum-sized input bypassed the absolute sparse retention bound")
	}
}

// A release decides each buffer of the memo on its own: an oversized dense bit set is dropped, and
// the small slot table beside it is kept, cleared.
func TestSparseMemoDenseReleasePolicy(t *testing.T) {
	needsScratchPools(t)
	slots := []uint64{1}
	p := &Parser{memo: nodeMemo{memoTable: memoTable[*valueimpl.Node]{slots: slots, front: slots[:0]}, firstCalls: firstCalls{seen: make([]uint64, 0, scratchKeepBytes/8+1)}}}
	p.release()
	if p.memo.seen != nil {
		t.Fatal("oversized dense bit set retained")
	}
	if cap(p.memo.slots) != 1 || slots[0] != 0 {
		t.Fatal("small slot table not kept cleared beside a dropped bit set")
	}
}
