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
		for k := range p.Memo.Doc.list {
			c := &p.Memo.Doc.list[k]
			if c.marks == nil {
				continue
			}
			entries := 0
			c.each(func(int, *MemoEntry) { entries++ })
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
			head := p.Memo.at(k.Pos)
			if had := head != nil && *head != nil; had {
				if _, ok := p.MemoGet(k); !ok && p.Memo.at(k.Pos) == nil {
					emptied++
				}
			}
			check("after a lookup")
			if rng.IntN(2) == 0 {
				e := p.Memo.Alloc()
				*e = docEntry(MemoEntry{Ok: true, End: int32(k.Pos)}, p.Gen, 0)
				p.MemoPut(k, e)
				check("after a store")
			}
		}
		p.Memo.CloseSlots()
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
