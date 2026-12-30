package state

import (
	"testing"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// docOnlyKey is the key at position 0 of a rule that only a Document memoizes, which reads one variable
// with the binding v.
func docOnlyKey(v any) MemoKey { return MemoKey{Rule: 1, Env: []any{v}, DocOnly: true} }

// storeDocOnly stores a result under docOnlyKey(v) and returns the cell of its entry, by which the tests
// know it.
func storeDocOnly(p *Parser, v any) *memoCell {
	p.memoStore(docOnlyKey(v), draftAt[*valueimpl.Node](0, nil, true, 0, false))
	return getDocOnly(p, v)
}

// getDocOnly returns the cell of the entry that a lookup of docOnlyKey(v) finds, or nil.
func getDocOnly(p *Parser, v any) *memoCell { return p.memoGet(docOnlyKey(v)).c }

// chainLen returns the number of entries of the memo, all at position 0.
func chainLen(p *Parser) int {
	live, _ := p.Memo.Counts()
	return live
}

// TestDocOnlyLookupPastTheFirstEntries checks that a lookup and a store of a rule that only a Document
// memoizes find the entry of their key however many entries stand before it, by the index of the
// position, whose hashes tell the assignments of equal strings apart.
func TestDocOnlyLookupPastTheFirstEntries(t *testing.T) {
	defer SetHashSecret(1<<40+7, 11, 13, 17)()
	const n = 3 * memoScan
	p := &Parser{Memo: NewDocumentMemo(), MemoAll: true}
	keys, stored := make([]any, n), make([]*memoCell, n)
	hashes := map[uint32]bool{}
	for i := range keys {
		keys[i] = p.binding("x")
		stored[i] = storeDocOnly(p, keys[i])
		hashes[p.Memo.hash(stored[i])] = true
	}
	if len(hashes) != n {
		t.Errorf("%d hashes of %d assignments", len(hashes), n)
	}
	for i, key := range keys {
		if got := getDocOnly(p, key); got != stored[i] {
			t.Fatalf("key %d of %d: found %v, want the entry stored under it", i, n, got != nil)
		}
	}
	if getDocOnly(p, p.binding("x")) != nil {
		t.Error("another assignment of the string: found an entry")
	}
	p.memoStore(docOnlyKey(keys[0]), draftAt[*valueimpl.Node](0, nil, true, 1, false))
	if got := p.memoGet(docOnlyKey(keys[0])); !got.found() || got.end() != 1 {
		t.Error("the store under the oldest key did not replace its entry")
	}
	if got, indexed := chainLen(p), len(p.Memo.index[0]); got != n || indexed != n {
		t.Errorf("%d entries and %d in the index, want %d", got, indexed, n)
	}
}

// TestEntriesOutOfReach checks that a parse removes the entries of earlier parses whose keys hold an
// assignment, in front of the first entries and behind them, before it builds an index, and keeps those
// under initial values and values of other types.
func TestEntriesOutOfReach(t *testing.T) {
	const stale, kept = 2 * memoScan, memoScan + 8
	p := &Parser{Memo: NewDocumentMemo(), MemoAll: true}
	entries := map[any]*memoCell{}
	for i := range stale {
		storeDocOnly(p, p.binding("x"))
		if i < kept-1 {
			entries[i] = storeDocOnly(p, i)
		}
	}
	entries["x"] = storeDocOnly(p, "x")
	p.Memo.EndParse()
	if p.Memo.index != nil || p.Memo.indexBytes != 0 {
		t.Fatalf("%d indexes and %d bytes after they were dropped", len(p.Memo.index), p.Memo.indexBytes)
	}

	p.Memo.BeginParse()
	p = &Parser{Memo: p.Memo, MemoAll: true}
	own := p.binding("x")
	if getDocOnly(p, own) != nil {
		t.Fatal("found an entry under an assignment of this parse before a store")
	}
	if got, indexed := chainLen(p), len(p.Memo.index[0]); got != kept || indexed != kept {
		t.Fatalf("%d entries and %d in the index after a lookup, want %d", got, indexed, kept)
	}
	for key, e := range entries {
		if getDocOnly(p, key) != e {
			t.Errorf("the entry under %v is lost", key)
		}
	}
	e := storeDocOnly(p, own)
	if getDocOnly(p, own) != e {
		t.Error("the entry of this parse is not found")
	}
}
