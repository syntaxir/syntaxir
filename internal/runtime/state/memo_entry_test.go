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
// expectations, a present set of a leader of 16 or more, and a key that the cell cannot pack; and that a
// retired entry leaves nothing of its own to the next one, which reuses its cell and its records.
func TestMemoEntryKeepsWhatItIsGiven(t *testing.T) {
	const pos = 100
	errs := []recEntry{{}, {err: &sxirvalue.SyntaxError{}}, {list: &errList{n: 2}}}
	exps := [][]ExpID{nil, {ExpFar}, {3}, {1<<15 - 3}, {1<<15 - 2}, {3 | MsgBit}, {1<<15 - 2 | MsgBit}, {3, 1, 4}}
	keys := []memoKey{{rule: 1}, {rule: 1<<memoRuleBits - 2, min: 255, missing: true}, {rule: 1<<memoRuleBits - 1}, {rule: 2, min: 256, missing: true},
		{rule: -1, min: -1}, {rule: 3, env: []any{1, "a"}}, {rule: 1 << 20, env: []any{nil}}}
	node := &valueimpl.Node{}
	tab := NewMemoTable()
	var bytes uint64
	for round := range 2 {
		for _, dist := range []int{0, 1, memoFieldMax - 1, memoFieldMax, memoFieldMax + 1, 1<<31 - 1 - pos} {
			for _, rs := range errs {
				for _, xs := range exps {
					for _, present := range []uint32{0, 1 << 3, memoPresentMax, memoPresentMax + 1, 1 << 20, ^uint32(0)} {
						for ki, k := range keys {
							v, gen := node, uint32(0)
							if ki%2 == 1 {
								v = nil
							}
							if ki/2%2 == 1 {
								gen = memoGenMask >> memoGenShift
							}
							d := draftAt(pos, v, true, pos+dist, ki%3 == 0)
							d.recs, d.present = rs, present
							d.setExpected(pos+dist, xs)
							d.setReadSeed(ki%4 < 2)
							if e := storeDraft(&tab.memoTable, d, k, gen, 0); !e.pinned() || e.examined() < 1<<31 {
								t.Fatal("an entry without a record of its examined input can stay at an edit")
							}
							d.examine(ki%2 == 0, pos+dist)
							e := storeDraft(&tab.memoTable, d, k, gen, 0)
							if e.value() != v || e.vgen() != gen || !e.ok() || e.silent() != (ki%3 == 0) || e.before() != (ki%2 == 0) || e.readSeed() != (ki%4 < 2) || e.pinned() {
								t.Fatalf("the attributes of the entry at distance %d with the key %+v changed", dist, k)
							}
							holds := func(present uint32, shift int32) {
								t.Helper()
								if e.end() != pos+dist || e.examined() != pos+dist || e.far() != pos+dist {
									t.Fatalf("end %d, examined %d and far %d, want %d", e.end(), e.examined(), e.far(), pos+dist)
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
	if n := max(tab.cells.next, 1) + max(tab.exts.next, 1) + max(tab.rares.next, 1) - 3; n > 4 {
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
	if c, x, r := unsafe.Sizeof(memoCell{}), unsafe.Sizeof(memoExt{}), unsafe.Sizeof(memoRare{}); c != 24 || x != 48 || r != 32 {
		t.Fatalf("an entry and its records have %d, %d and %d bytes; the layout gives 24, 48 and 32", c, x, r)
	}
}

// nodeStart returns the position of an entry whose value is n.
func nodeStart(n *valueimpl.Node) int { return n.Start() }
