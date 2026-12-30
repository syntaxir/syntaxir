//go:build !sxir_budget_controls_reference

package state

import (
	"math/bits"
	"math/rand/v2"
	"testing"
)

// TestDocumentMemoHoldsSlotsForEntriesOnly checks that the memo of a Document holds a slot for exactly the
// positions with entries after each store, lookup and edit of a long run, in which entries go by edits at
// their positions and by lookups that find them too many edits behind.
func TestDocumentMemoHoldsSlotsForEntriesOnly(t *testing.T) {
	t.Parallel()
	const reach = 5000
	rng := rand.New(rand.NewPCG(1, 2))
	p := docParser()
	check := func(when string) {
		t.Helper()
		entries, slots := 0, 0
		p.Memo.doc.each(func(_ int, link uint64) {
			if link != 0 {
				entries++
			}
		})
		for _, c := range p.Memo.doc.list {
			for _, g := range c.g {
				slots += bits.OnesCount64(g.mask)
			}
		}
		if slots != entries {
			t.Fatalf("%s: slots for %d positions, %d of them with entries", when, slots, entries)
		}
	}
	emptied := 0
	for range 40 {
		for range 200 {
			k := MemoKey{Pos: rng.IntN(reach)}
			had := p.Memo.slot(k.Pos) != nil
			if _, ok := p.MemoGet(k); !ok && had && p.Memo.slot(k.Pos) == nil {
				emptied++
			}
			check("after a lookup")
			if rng.IntN(2) == 0 {
				p.MemoPut(k, MemoStored{CtxResult: CtxResult{Ok: true, End: int32(k.Pos)}, Applied: p.Gen})
				check("after a store")
			}
		}
		for range rng.IntN(100) {
			start, n := rng.IntN(reach), rng.IntN(3)
			p.Edits = EditMemo(p.Memo, p.Edits, DocEdit{Start: start, End: start + n, Delta: rng.IntN(3) - n})
			p.Gen = uint32(len(p.Edits))
			check("after an edit")
		}
	}
	if emptied == 0 {
		t.Fatal("no lookup removed the last entry of a position")
	}
}
