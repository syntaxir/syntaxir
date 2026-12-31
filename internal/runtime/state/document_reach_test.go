package state

import "testing"

// docOnlyKey is the key at position 0 of a rule that only a Document memoizes, which reads one variable
// with the binding v.
func docOnlyKey(v any) MemoKey { return MemoKey{Rule: 1, Env: []any{v}, DocOnly: true} }

// storeDocOnly stores a new entry under docOnlyKey(v) and returns it.
func storeDocOnly(p *Parser, v any) *MemoEntry { return p.MemoPut(docOnlyKey(v), p.Memo.Alloc()) }

// chainLen returns the number of entries at position 0.
func chainLen(p *Parser) (n int) {
	for e := *p.Memo.at(0); e != nil; e = e.Next {
		n++
	}
	return n
}

// TestDocOnlyLookupPastTheFirstEntries checks that a lookup and a store of a rule that only a Document
// memoizes find the entry of their key however many entries stand before it, by the index of the
// position, whose hashes tell the assignments of equal strings apart.
func TestDocOnlyLookupPastTheFirstEntries(t *testing.T) {
	defer SetHashSecret(1<<40+7, 11, 13, 17)()
	const n = 3 * memoScan
	p := &Parser{Memo: NewMemoTable(), MemoAll: true}
	keys, stored := make([]any, n), make([]*MemoEntry, n)
	hashes := map[uint32]bool{}
	for i := range keys {
		keys[i] = p.binding("x")
		stored[i] = storeDocOnly(p, keys[i])
		hashes[p.Memo.entryHash(stored[i])] = true
	}
	if len(hashes) != n {
		t.Errorf("%d hashes of %d assignments", len(hashes), n)
	}
	for i, key := range keys {
		if got, ok := p.MemoGet(docOnlyKey(key)); !ok || got != stored[i] {
			t.Fatalf("key %d of %d: found %v, want the entry stored under it", i, n, ok)
		}
	}
	if _, ok := p.MemoGet(docOnlyKey(p.binding("x"))); ok {
		t.Error("another assignment of the string: found an entry")
	}
	e := storeDocOnly(p, keys[0])
	if got, _ := p.MemoGet(docOnlyKey(keys[0])); got != e {
		t.Error("the store under the oldest key did not replace its entry")
	}
	if got, indexed := chainLen(p), len(p.Memo.Index[0]); got != n || indexed != n {
		t.Errorf("%d entries and %d in the index, want %d", got, indexed, n)
	}
}

// TestEntriesOutOfReach checks that a parse removes the entries of earlier parses whose keys hold an
// assignment, in front of the first entries and behind them, before it builds an index, and keeps those
// under initial values and values of other types.
func TestEntriesOutOfReach(t *testing.T) {
	const stale, kept = 2 * memoScan, memoScan + 8
	p := &Parser{Memo: NewMemoTable(), MemoAll: true}
	entries := map[any]*MemoEntry{}
	for i := range stale {
		storeDocOnly(p, p.binding("x"))
		if i < kept-1 {
			entries[i] = storeDocOnly(p, i)
		}
	}
	entries["x"] = storeDocOnly(p, "x")
	p.Memo.DropIndexes()
	if p.Memo.Index != nil || p.Memo.IndexBytes != 0 {
		t.Fatalf("%d indexes and %d bytes after they were dropped", len(p.Memo.Index), p.Memo.IndexBytes)
	}

	p = &Parser{Memo: p.Memo, MemoAll: true, Reach: p.Memo.Assignments()}
	own := p.binding("x")
	if _, ok := p.MemoGet(docOnlyKey(own)); ok {
		t.Fatal("found an entry under an assignment of this parse before a store")
	}
	if got, indexed := chainLen(p), len(p.Memo.Index[0]); got != kept || indexed != kept {
		t.Fatalf("%d entries and %d in the index after a lookup, want %d", got, indexed, kept)
	}
	for key, e := range entries {
		if got, _ := p.MemoGet(docOnlyKey(key)); got != e {
			t.Errorf("the entry under %v is lost", key)
		}
	}
	e := storeDocOnly(p, own)
	if got, _ := p.MemoGet(docOnlyKey(own)); got != e {
		t.Error("the entry of this parse is not found")
	}
}
