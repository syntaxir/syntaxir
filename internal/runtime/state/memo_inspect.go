package state

import (
	"slices"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// MemoStored is an entry of the memo with the parts that the table packs (memo_table.go) read out: its
// key, its result at the position of the key, the edits of the Document that it accounts for, and how far
// those that its value has not taken yet moved it. The parsing paths use the entry in its table
// (memoHit); the reports and the tests of the memo read and store entries in this form.
type MemoStored struct {
	Key MemoKey
	CtxResult
	Present uint32
	Applied uint32
	Shift   int32
}

// stored returns the entry e.
func stored(e memoHit[*valueimpl.Node]) MemoStored {
	k := e.key()
	from := e.pos
	if e.before() {
		from--
	}
	return MemoStored{
		Key: MemoKey{Rule: int(k.rule), Pos: e.pos, Min: int(k.min), Env: k.env, MissingSilent: k.missing},
		CtxResult: CtxResult{Node: e.value(), Errs: e.recs(), Exps: append([]ExpID(nil), e.exps()...), End: int32(e.end()),
			Examined: uint32(e.examined()), From: int32(from), Far: int32(e.far()), Ok: e.ok(), silent: e.silent(), Positional: e.pinned()},
		Present: e.present(), Applied: e.vgen(), Shift: e.shift(),
	}
}

// Each calls f with every entry of the table, by position and in each chain from the newest on.
func (t *MemoTable) Each(f func(MemoStored)) {
	t.each(func(e memoHit[*valueimpl.Node]) { f(stored(e)) })
}

// Len returns the number of the entries of the table.
func (t *MemoTable) Len() int {
	live, _ := t.counts()
	return live
}

// SlotStorage returns the bytes of the slots that the table holds, by capacity.
func (t *MemoTable) SlotStorage() uint64 {
	return uint64(cap(t.front))*memoSlotBytes + t.few.storage() + t.doc.bytes()
}

// Indexes returns the number of the positions that the table has an index for, and the bytes that it
// counts for the indexes.
func (t *MemoTable) Indexes() (positions int, bytes uint64) { return len(t.index), t.indexBytes }

// Load returns the entry with the key k, whatever edits it accounts for, and reports whether there is
// one. It changes nothing in the table.
func (t *MemoTable) Load(k MemoKey) (x MemoStored, ok bool) {
	key := k.key()
	packed := key.packed()
	head := t.slot(k.Pos - t.base)
	if head == nil {
		return x, false
	}
	for c := t.cellOf(*head); c != nil; c = t.cellOf(c.key) {
		if t.matches(c, &key, packed) {
			return stored(memoHit[*valueimpl.Node]{t: &t.memoTable, c: c, pos: k.Pos}), true
		}
	}
	return x, false
}

// Store stores x under its key, in place of the entry with that key.
func (t *MemoTable) Store(x MemoStored) { t.storeResult(x.Key, &x.CtxResult, x.Present, x.Applied) }

// draftOf returns the draft of the result x at pos with the present set given.
func draftOf(pos int, x *CtxResult, present uint32) *memoDraft[*valueimpl.Node] {
	d := &memoDraft[*valueimpl.Node]{v: x.Node, ref: memoAttrs(x.Node != nil, x.Ok, x.silent), pos: pos, end: int(x.End), recs: x.Errs, present: present}
	d.setExpected(int(x.Far), x.Exps)
	d.examine(int(x.From) < pos, int(x.Examined))
	if x.Positional {
		d.pin()
	}
	return d
}

// storeResult stores the result x under k in place of the entry with that key.
func (t *MemoTable) storeResult(k MemoKey, x *CtxResult, present, gen uint32) {
	key := k.key()
	t.store(draftOf(k.Pos, x, present), &key, gen, 0, func(memoHit[*valueimpl.Node]) bool { return false })
}

// Floor returns the first position that the table holds entries for: Prune raises it.
func (t *MemoTable) Floor() int { return t.base }

// Holders returns a function that counts the references to v in the storage that the table holds now, also
// after the table gave that storage up (Reset).
func (t *MemoTable) Holders(v *valueimpl.Node) func() int {
	chunks := slices.Clone(t.vals.chunks)
	return func() (n int) {
		for _, c := range chunks {
			for _, x := range c {
				if x == v {
					n++
				}
			}
		}
		return n
	}
}

// EachCurrent calls f with every entry that the edits of the Document leave valid, in the order of Each,
// after it brought the entry up to date with them as a lookup does (AdvanceEntry).
func (t *MemoTable) EachCurrent(edits []DocEdit, f func(MemoStored)) {
	t.each(func(e memoHit[*valueimpl.Node]) {
		if int(e.vgen()) == len(edits) || AdvanceEntry(e, e.pos, edits) {
			f(stored(e))
		}
	})
}
