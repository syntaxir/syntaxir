package state

import "syntaxir.dev/sxir/pkg/runtime/value/impl"

// MemoTable is the memo of a parse, (rule, position, binding level, values of the rule's variables) →
// result: the table of its entries (memo_table.go) and the record of the calls whose memoization the
// parse defers. A stream and a reader parse prune the table in the order of the positions, and the
// edits of a Document splice it (EditMemo).
type MemoTable struct {
	memoTable[*valueimpl.Node]
	// firstCalls records the calls whose memoization a whole-input parse defers (seen.first).
	firstCalls
	// assignments counts the assignments of string variables that the Document parses of the table
	// made (assign); Reset, which drops every entry, clears it.
	assignments uint64
}

// assign returns the stamp of an assignment of a string variable in a Document parse: one that no other
// assignment that an entry of the table may hold in its key has.
func (t *MemoTable) assign() uint64 {
	t.assignments++
	return t.assignments
}

// BeginParse readies the table for a parse of its Document: the entries whose keys hold an assignment of
// an earlier parse are out of its reach (memoTable.reach).
func (t *MemoTable) BeginParse() { t.reach = t.assignments }

// EndParse ends a parse of the Document of the table (memoTable.dropIndexes).
func (t *MemoTable) EndParse() { t.dropIndexes() }

// sparseMemo enables the sparse first-call record (firstCalls.sparse); the reference build
// sxir_reference_sparse_memo disables it.
const sparseMemo = SparseMemo

func NewMemoTable() *MemoTable { return &MemoTable{} }

// NewDocumentMemo returns an empty table for the parses of a Document, which its edits splice.
func NewDocumentMemo() *MemoTable {
	return &MemoTable{memoTable: memoTable[*valueimpl.Node]{doc: &docSlots[uint64]{}}}
}

// Empty reports whether no store has reached the table since it was made: it has no slots.
func (t *MemoTable) Empty() bool { return t.empty() }

// joinStored reports whether a store of e under the key of x, the entry stored there, keeps x: the join
// of the two, which answers every call that either answers (CallBegin). A store never narrows the calls
// that a current entry answers (see "Evaluations of Rules" in spec/runtime/parsing.md). x stays if it was
// computed outside a lookahead and e inside one; otherwise e replaces it and takes its present set, to
// which the caller adds that of e's context (CallEnd). Both read no growing result, so each is the result
// of the call outside every context: neither makes a call at the position that a growth of either present
// set would answer, and the result holds in every context whose growths are in their union. An entry that
// a lookup would not return, one that lags behind an edit it cannot be advanced past (AdvanceEntry), is
// not current: e replaces it.
func (p *Parser) joinStored(x, e memoHit[*valueimpl.Node]) bool {
	if x.vgen() != p.Gen && !AdvanceEntry(x, x.pos, p.Edits[:p.Gen]) {
		return false
	}
	return x.stays(e)
}

// memoPositions returns the slots of the memo table of p for the whole input, one for each position of
// the input and one for its end, when the parse has the whole input; 0 for a stream and a reader parse.
func (p *Parser) memoPositions() int {
	if p.Reader != nil || p.Stream || p.Memo.base != 0 {
		return 0
	}
	return p.Loaded() + 1
}

// key returns k without its position, as the table holds it.
func (k *MemoKey) key() memoKey {
	return memoKey{rule: int32(k.Rule), min: int32(k.Min), missing: k.MissingSilent, ident: k.DocOnly, env: k.Env}
}

// ChargedBytes returns the memory count of the memo: its table (tableBytes) and the record of first
// calls.
func (t *MemoTable) ChargedBytes() uint64 { return t.tableBytes() + t.firstCalls.chargedBytes() }

// StorageBytes returns the bytes of the storage that the memo holds, in use or not.
func (t *MemoTable) StorageBytes() uint64 { return t.reserved() + t.FirstCallStorage() }

// Counts returns the number of the entries of the memo, and of the retired ones that it keeps for
// later stores.
func (t *MemoTable) Counts() (live, retired int) { return t.counts() }

// Reset empties the memo for another parse, keeping of its storage what fits the budget b: that of the
// table, then the record of first calls.
func (t *MemoTable) Reset(b *KeepBudget) {
	kept := t.keep(b)
	t.firstCalls.reset(b)
	*t = MemoTable{memoTable: kept, firstCalls: t.firstCalls}
}

// Prune discards the entries at positions before pos.
func (t *MemoTable) Prune(pos int) {
	if k := pos - t.base; k > 0 {
		t.prune(k)
	}
}

// Splice applies the last of edits to the table (memoTable.splice); the edits before it are applied to
// the entries at its positions first (AdvanceEntry). Only the tables of Documents (NewDocumentMemo) are
// spliced.
func (t *MemoTable) Splice(edits []DocEdit) {
	n := len(edits)
	ed := edits[n-1]
	t.splice(memoEdit{start: ed.Start, end: ed.End, delta: ed.Delta, shift: int32(ed.Delta)}, n,
		func(e memoHit[*valueimpl.Node]) bool { return AdvanceEntry(e, e.pos, edits[:n-1]) })
}

// dropIndex drops the index of the slot i, if there is one.
func (t *MemoTable) dropIndex(i int) {
	if ix := t.index[i]; ix != nil {
		t.indexBytes -= min(t.indexBytes, indexBytes(ix))
		delete(t.index, i)
	}
}

// detach takes the chain at the slot i, which is head, out of the table, puts the chain rest behind it
// and returns the whole. The entries stay in the table's storage, as an anchor of a reader parse holds
// them (Anchor.memo).
func (t *MemoTable) detach(i int, head *uint64, rest uint64) uint64 {
	link := head
	for *link&memoRefMask != 0 {
		link = &t.cellOf(*link).key
	}
	setLink(link, memoRef(rest))
	all := *head
	*head = 0
	t.dropIndex(i)
	return all
}

// findIn returns the link that names the entry with the key k in the chain that starts at head, which no
// slot holds (detach), and the entry; none and the last link if there is none.
func (t *MemoTable) findIn(head *uint64, k *memoKey) (link *uint64, c *memoCell) {
	packed := k.packed()
	for link = head; *link&memoRefMask != 0; link = &c.key {
		if c = t.cellOf(*link); t.matches(c, k, packed) {
			return link, c
		}
	}
	return link, nil
}
