package state

// The hash indexes of the long chains of a MemoTable, over the shared memoIndex (memo_index.go).

// indexAt returns the index of the entries at pos, whose chain starts at head, building it when the
// position has none yet.
func (t *MemoTable) indexAt(pos int, head *MemoEntry) memoIndex[MemoEntry] {
	return indexAt(&t.Index, &t.IndexBytes, pos, head, func(e *MemoEntry) *MemoEntry { return e.Next }, t.entryHash)
}

// entryHash returns the hash of the key of the entry e of t (keyHash). An entry of a Document, whose
// chains outlive a parse and whose edits join them (Splice), keeps it in its record of edits, so its key is
// hashed once, however many indexes and edits read it.
func (t *MemoTable) entryHash(e *MemoEntry) uint32 {
	if t.Doc != nil {
		e.ext(t)
	}
	if e.x == nil {
		return keyHash(e.Rule, e.Min, e.missingSilent, e.EnvKey())
	}
	if e.x.hash == 0 {
		e.x.hash = keyHash(e.Rule, e.Min, e.missingSilent, e.EnvKey())
	}
	return e.x.hash
}

// dropIndex drops the index of pos.
func (t *MemoTable) dropIndex(pos int) {
	t.IndexBytes -= min(t.IndexBytes, indexBytes(t.Index[pos]))
	delete(t.Index, pos)
}

// reindex makes the index of pos, if it has one, hold e where it held x, which has the key of e and
// is replaced by it in the chain.
func (t *MemoTable) reindex(pos int, x, e *MemoEntry) {
	ix := t.Index[pos]
	if ix == nil {
		return
	}
	slot, _ := ix.probe(t.entryHash(x), func(y *MemoEntry) bool { return y == x })
	ix[slot] = e
}
