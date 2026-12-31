//go:build !sxir_budget_controls_reference

package state

import (
	"math/rand/v2"
	"testing"
)

// TestDocumentMemoHoldsSlotsForEntriesOnly checks that the packed chunks of the memo of a Document hold a slot
// for exactly the positions with entries after each store, lookup and edit of a long run, in which entries go
// by edits at their positions and by lookups that find them too many edits behind.
func TestDocumentMemoHoldsSlotsForEntriesOnly(t *testing.T) {
	t.Parallel()
	const reach = 30_000
	rng := rand.New(rand.NewPCG(1, 2))
	p := docParser()
	packed := false
	check := func(when string) {
		t.Helper()
		for k := range p.Memo.doc.list {
			c := &p.Memo.doc.list[k]
			if !c.packed {
				continue
			}
			entries := 0
			c.each(func(int, uint64) { entries++ })
			if len(c.s) != entries {
				t.Fatalf("%s: chunk %d has %d slots for %d positions with entries", when, k, len(c.s), entries)
			}
			packed = packed || entries > 0
		}
	}
	emptied := 0
	for range 40 {
		for range 200 {
			k := MemoKey{Pos: rng.IntN(reach)}
			head := p.Memo.slot(k.Pos)
			if had := head != nil && *head != 0; had {
				if _, ok := p.MemoGet(k); !ok && p.Memo.slot(k.Pos) == nil {
					emptied++
				}
			}
			check("after a lookup")
			if rng.IntN(2) == 0 {
				p.MemoPut(k, MemoStored{CtxResult: CtxResult{Ok: true, End: int32(k.Pos)}, Applied: p.Gen})
				check("after a store")
			}
		}
		p.Memo.EndParse()
		check("after a parse")
		for range rng.IntN(100) {
			start, n := rng.IntN(reach), rng.IntN(3)
			p.Edits = EditMemo(p.Memo, p.Edits, DocEdit{Start: start, End: start + n, Delta: rng.IntN(3) - n})
			p.Gen = uint32(len(p.Edits))
			check("after an edit")
		}
	}
	if emptied == 0 || !packed {
		t.Fatalf("%d lookups removed the last entry of a position in a packed chunk; a packed chunk with entries: %v", emptied, packed)
	}
}

// TestDeletionAfterAnEarlyErrorLooksAtCoveredPositions checks that an edit looks for entries only at the
// positions that a parse reached: when the only store of a parse is near the start of a long text, the deletion
// of all that follows passes the rest of the first chunk.
func TestDeletionAfterAnEarlyErrorLooksAtCoveredPositions(t *testing.T) {
	t.Parallel()
	const text = 1 << 20
	p := docParser()
	p.In = make([]rune, text)
	p.MemoPut(MemoKey{Pos: 5}, MemoStored{CtxResult: CtxResult{Ok: true, End: 5, From: 5, Examined: 5, Far: 5}, Applied: p.Gen})
	p.Memo.EndParse()
	if n := p.Memo.doc.n; n != docChunkSlots {
		t.Fatalf("the slots cover %d positions, want %d", n, docChunkSlots)
	}
	had := p.Memo.doc.passed
	p.Edits = EditMemo(p.Memo, p.Edits, DocEdit{Start: 10, End: text, Delta: 10 - text})
	if passed := p.Memo.doc.passed - had; passed != docChunkSlots-10 {
		t.Errorf("the deletion of %d positions looked at %d of them, want %d", text-10, passed, docChunkSlots-10)
	}
	if live, _ := p.Memo.Counts(); live != 1 {
		t.Error("the entry before the deletion is gone")
	}
}
