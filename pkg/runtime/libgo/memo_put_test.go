package libgo

import (
	"math/rand/v2"
	"reflect"
	"testing"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// TestMemoPutStoresAsStore stores the same drafts in two tables, in one through put where put takes them and in
// the other through store alone, and checks that the tables stay equal in every slot, cell, record and count: with and
// without values, for failures, for results that a cell does not hold, for keys stored again, for chains longer than
// a walk, over cells that a prune or a store retired, in the table of a parse from scratch and of a Document, and
// before and past the edits that an entry may lag behind.
func TestMemoPutStoresAsStore(t *testing.T) {
	current := func(memoHit[any]) bool { return true }
	for _, c := range []struct {
		name string
		doc  bool
		gen  uint32
	}{{"scratch", false, 0}, {"Document", true, 3}, {"Document past the limit of edits", true, pendingEditLimit + 1}} {
		t.Run(c.name, func(t *testing.T) {
			rng := rand.New(rand.NewPCG(1, uint64(c.gen)))
			got, want := &memoTable[any]{}, &memoTable[any]{}
			if c.doc {
				got.doc, want.doc = &docSlots[uint64]{}, &docSlots[uint64]{}
			}
			const positions = 1500
			taken, left := 0, 0
			for step := range 12000 {
				pos := got.base + rng.IntN(1+min(step/8, positions-got.base-1))
				if rng.IntN(20) == 0 {
					pos = got.base // a long chain
				}
				k := memoKey{rule: int32(rng.IntN(60)), min: int32(rng.IntN(2))}
				if rng.IntN(40) == 0 {
					k.rule = 1 << memoRuleBits
				}
				var v any
				if rng.IntN(3) > 0 {
					v = step
				}
				dist := func() int {
					if rng.IntN(40) == 0 {
						return memoFieldMax - 1 + rng.IntN(3)
					}
					return rng.IntN(100)
				}
				d := draftAt(pos, v, rng.IntN(3) > 0, pos+dist(), rng.IntN(4) == 0)
				d.present = uint32(rng.IntN(memoPresentMax+1) * (rng.IntN(20) / 10))
				if rng.IntN(40) == 0 {
					d.present = memoPresentMax + 1
				}
				d.setExpected(pos+dist(), [][]ExpID{nil, {ExpFar}, {7}, {7 | MsgBit}, {1<<15 - 2}, {3, 4}}[min(rng.IntN(60), 5)*rng.IntN(2)])
				if rng.IntN(3) > 0 {
					d.examine(rng.IntN(2) == 0, pos+dist())
				}
				if rng.IntN(50) == 0 {
					d.recs = recEntry{err: &sxirvalue.SyntaxError{}}
				}
				e := *d
				if d.plain() && got.put(d.v, d.ref, d.pos, d.end, d.examined, d.reach, d.far, d.exps, k.packed(), c.gen) {
					taken++
				} else {
					left++
					got.store(d, &k, c.gen, positions, current)
				}
				want.store(&e, &k, c.gen, positions, current)
				if !c.doc && step%3000 == 2999 {
					got.prune(40)
					want.prune(40)
				}
				if step%200 == 199 && !reflect.DeepEqual(got, want) {
					t.Fatalf("the tables differ after %d stores", step+1)
				}
			}
			if c.gen > pendingEditLimit {
				if taken != 0 {
					t.Fatalf("put took %d stores where a chain may hold entries to remove", taken)
				}
			} else if taken < 1000 || left < 1000 {
				t.Fatalf("put took %d stores and left %d: the drafts try only one of the two", taken, left)
			}
		})
	}
}
