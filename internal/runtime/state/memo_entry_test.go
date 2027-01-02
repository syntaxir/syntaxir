package state

import (
	"slices"
	"testing"
	"unsafe"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// docEntry returns an entry of a table of its own at pos with the result x, which accounts for vgen
// edits, which moved its value, if it has one, by shift.
func docEntry(pos int, x CtxResult, vgen uint32, shift int32) memoHit[*valueimpl.Node] {
	e := storeDraft(&NewDocumentMemo().memoTable, draftOf(pos, &x, 0), memoKey{}, vgen, pos+1)
	e.advance(int(vgen), shift)
	return e
}

// TestMemoEntryKeepsWhatItIsGiven checks that an entry gives back what its draft was given, whether
// its cell holds it or an extension does: the edits it accounts for, the end, the examined input and the
// farthest failure at and past what the cell holds, the errors, a set of no, one or several
// expectations, a present set that the cell holds and larger ones, and a key that the cell cannot pack; and that a
// retired entry leaves nothing of its own to the next one, which reuses its cell and its records.
func TestMemoEntryKeepsWhatItIsGiven(t *testing.T) {
	const pos = 100
	// The distances of the end, the examined end and the farthest failure: equal ones, and those around the widths
	// of a cell, for the examined end and for how far before it the other two lie.
	dists := [][3]int{{73, 73, 10}, {74, 74, 10}, {10, 73, 73}, {10, 74, 74}, {10, 74, 11}, {10, 500, 499}, {1, 4095, 0}, {1, 4096, 0}, {0, 4095, 4095}, {0, 1 << 16, 1}}
	for _, d := range []int{0, 1, 1<<memoReachBits - 1, 1 << memoReachBits, 1<<16 - 1, 1 << 16, 1<<31 - 1 - pos} {
		dists = append(dists, [3]int{d, d, d})
	}
	errs := []recEntry{{}, {err: &sxirvalue.SyntaxError{}}, {list: &errList{n: 2}}}
	exps := [][]ExpID{nil, {ExpFar}, {3}, {1<<15 - 3}, {1<<15 - 2}, {3 | MsgBit}, {1<<14 - 3 | MsgBit}, {1<<14 - 2 | MsgBit}, {1<<15 - 2 | MsgBit}, {3, 1, 4}}
	keys := []memoKey{{rule: 1}, {rule: 1<<memoRuleBits - 2, min: 255, missing: true}, {rule: 1<<memoRuleBits - 1}, {rule: 2, min: 256, missing: true},
		{rule: -1, min: -1}, {rule: 3, env: []any{1, "a"}}, {rule: 1 << 20, env: []any{nil}}}
	node := &valueimpl.Node{}
	tab := NewMemoTable()
	var bytes uint64
	for round := range 2 {
		for di, dist := range dists {
			end, reach, far := pos+dist[0], pos+dist[1], pos+dist[2]
			for _, rs := range errs {
				for _, xs := range exps {
					for _, present := range []uint32{0, 1 << 3, 1<<memoSideBits - 1, 1 << memoSideBits, 1 << 20, ^uint32(0)} {
						for ki, k := range keys {
							v, gen := node, uint32(0)
							if ki%2 == 1 {
								v = nil
							}
							if ki/2%2 == 1 {
								gen = memoGenMask >> memoGenShift
							}
							ok := di%4 != ki%4
							if !ok {
								end = pos // a failure has no end
							} else {
								end = pos + dist[0]
							}
							d := draftAt(pos, v, ok, pos+dist[0], ki%3 == 0)
							d.recs, d.present = rs, present
							d.setExpected(far, xs)
							d.setReadSeed(ki%4 < 2)
							if e := storeDraft(&tab.memoTable, d, k, gen, 0); e.value() != v || !e.pinned() || e.examined() < 1<<31 || e.end() != end || e.far() != far || e.present() != present || !slices.Equal(e.exps(), xs) {
								t.Fatalf("the entry without a record of its examined input reads end %d, examined %d, far %d, present %#x and expectations %v", e.end(), e.examined(), e.far(), e.present(), e.exps())
							}
							d.examine(ki%2 == 0, reach)
							e := storeDraft(&tab.memoTable, d, k, gen, 0)
							if e.value() != v || e.vgen() != gen || e.ok() != ok || e.silent() != (ki%3 == 0) || e.before() != (ki%2 == 0) || e.readSeed() != (ki%4 < 2) || e.pinned() {
								t.Fatalf("the attributes of the entry at the distances %d with the key %+v changed", dist, k)
							}
							holds := func(present uint32, shift int32) {
								t.Helper()
								if e.end() != end || e.examined() != reach || e.far() != far {
									t.Fatalf("end %d, examined %d and far %d, want %d, %d and %d", e.end(), e.examined(), e.far(), end, reach, far)
								}
								if e.recs() != rs || !slices.Equal(e.exps(), xs) || e.present() != present || e.shift() != shift {
									t.Fatalf("errors %+v, expectations %v, present set %#x and shift %d, want %+v, %v, %#x and %d", e.recs(), e.exps(), e.present(), e.shift(), rs, xs, present, shift)
								}
							}
							holds(present, 0)
							if len(xs) > 1 && &e.exps()[0] != &xs[0] {
								t.Fatal("the expectations are not the set the entry was given")
							}
							if got := e.key(); got.rule != k.rule || got.min != k.min || got.missing != k.missing || !slices.Equal(got.env, k.env) {
								t.Fatalf("key %+v, want %+v", got, k)
							}
							if !tab.matches(e.c, &k, k.packed()) {
								t.Fatalf("the entry does not match its key %+v", k)
							}
							for _, other := range keys {
								if (other.rule != k.rule || other.min != k.min) && tab.matches(e.c, &other, other.packed()) {
									t.Fatalf("the entry of the key %+v matches %+v", k, other)
								}
							}
							// An edit and a join of present sets change the entry where it is.
							shift := int32(0)
							if v != nil {
								shift = 5
								e.advance(int(gen), shift)
								holds(present, shift)
							}
							e.setPresent(^uint32(0))
							holds(^uint32(0), shift)
							tab.unlink(tab.slot(pos), e.c)
						}
					}
				}
			}
		}
		if round == 0 {
			bytes = tab.tableBytes()
		} else if tab.tableBytes() != bytes {
			t.Fatalf("entries that reuse retired ones took new records: %d bytes, %d before", tab.tableBytes(), bytes)
		}
	}
	used := func(kind int) memoRef { // the records taken, all in the first block of the kind
		return max(tab.cells.kinds[kind].next&(memoBlockLen-1), 1) - 1 + memoRef(kind)
	}
	if n := used(0) + used(1) + 1 + max(tab.exts.next, 1) + max(tab.rares.next, 1) - 3; n > 4 {
		t.Fatalf("one entry at a time took %d records", n)
	}
}

// TestMemoEntrySizes pins the sizes of an entry and of its records on 64-bit platforms: the memory
// limit counts each at its size (memoSlab.bytes), so a field that moves between them moves the counts
// that the budget tests pin.
func TestMemoEntrySizes(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("sizes of 64-bit platforms")
	}
	if c, x, r := unsafe.Sizeof(memoCell{}), unsafe.Sizeof(memoExt{}), unsafe.Sizeof(memoRare{}); c != 16 || x != 48 || r != 32 {
		t.Fatalf("an entry and its records have %d, %d and %d bytes; the layout gives 16, 48 and 32", c, x, r)
	}
}

// nodeStart returns the position of an entry whose value is n.
func nodeStart(n *valueimpl.Node) int { return n.Start() }
