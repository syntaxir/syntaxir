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
// a walk, over cells that a prune or a store retired, for positions that a prune has passed, in the table of a parse
// from scratch and of a Document, before and past the edits that an entry may lag behind, and where a chain holds
// entries out of reach, whose keys hold assignments of an earlier parse.
func TestMemoPutStoresAsStore(t *testing.T) {
	current := func(memoHit[any]) bool { return true }
	for _, c := range []struct {
		name string
		doc  bool
		gen  uint32
		// reach, if not 0, is the reach of the tables from two thirds of the stores on.
		reach uint64
	}{
		{"scratch", false, 0, 0},
		{"Document", true, 3, 0},
		{"Document past the limit of edits", true, pendingEditLimit + 1, 0},
		{"Document with entries out of reach", true, 3, 100},
	} {
		t.Run(c.name, func(t *testing.T) {
			rng := rand.New(rand.NewPCG(1, uint64(c.gen)))
			got, want := &memoTable[any]{}, &memoTable[any]{}
			if c.doc {
				got.doc, want.doc = &docSlots[uint64]{}, &docSlots[uint64]{}
			}
			const positions, steps = 1500, 12000
			// barred counts the stores that put took where a chain may hold entries to remove.
			taken, left, barred, below := 0, 0, 0, 0
			for step := range steps {
				if c.reach != 0 && step == steps*2/3 {
					// The next parse of the Document: what it assigns has later stamps.
					for _, m := range []*memoTable[any]{got, want} {
						m.dropIndexes()
						m.reach = c.reach
					}
				}
				pos := got.base + rng.IntN(1+min(step/8, positions-got.base-1))
				if rng.IntN(20) == 0 {
					pos = got.base // a long chain
				}
				if got.base > 0 && rng.IntN(50) == 0 {
					pos = got.base - 1 - rng.IntN(got.base)
					below++
				}
				k := memoKey{rule: int32(rng.IntN(60)), min: int32(rng.IntN(2))}
				if rng.IntN(40) == 0 {
					k.rule = 1 << memoRuleBits
				}
				if c.reach != 0 && rng.IntN(4) == 0 {
					k.env, k.ident = []any{assigned{s: "x", stamp: got.reach + 1 + rng.Uint64N(2*c.reach)}}, true
				}
				var v any
				if rng.IntN(3) > 0 {
					v = step
				}
				dist := func() int {
					if rng.IntN(40) == 0 {
						return []int{1 << memoReachBits, 1 << 16}[rng.IntN(2)] - 1 + rng.IntN(3)
					}
					return rng.IntN(100)
				}
				// Most calls look a little past their end and fail a little before it.
				end := dist()
				reach := end + rng.IntN(64)
				far := max(reach-rng.IntN(64), 0)
				if rng.IntN(20) == 0 {
					reach, far = dist(), dist()
				}
				d := draftAt(pos, v, rng.IntN(3) > 0, pos+end, rng.IntN(4) == 0)
				d.present = uint32(rng.IntN(1<<memoSideBits) * (rng.IntN(20) / 10))
				if rng.IntN(40) == 0 {
					d.present = 1 << memoSideBits
				}
				d.setExpected(pos+far, [][]ExpID{nil, {ExpFar}, {7}, {7 | MsgBit}, {1<<15 - 2}, {3, 4}}[min(rng.IntN(60), 5)*rng.IntN(2)])
				if rng.IntN(3) > 0 {
					d.examine(rng.IntN(2) == 0, pos+reach)
				}
				if rng.IntN(50) == 0 {
					d.recs = recEntry{err: &sxirvalue.SyntaxError{}}
				}
				e := *d
				if len(k.env) == 0 && d.plain() && got.put(d.v, d.ref, d.pos, d.end, d.examined, d.reach, d.far, d.exps, k.packed(), c.gen) {
					taken++
					if got.reach != 0 || c.gen > pendingEditLimit {
						barred++
					}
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
			if barred != 0 {
				t.Fatalf("put took %d stores where a chain may hold entries to remove", barred)
			}
			if c.gen <= pendingEditLimit && (taken < 1000 || left < 1000) {
				t.Fatalf("put took %d stores and left %d: the drafts try only one of the two", taken, left)
			}
			if !c.doc && below < 100 {
				t.Fatalf("only %d stores were at positions that a prune had passed", below)
			}
		})
	}
}
