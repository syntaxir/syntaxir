package state

// draftAt returns the draft of a result at pos, without expectations and without a record of the input
// that the call examined.
func draftAt[V comparable](pos int, v V, ok bool, end int, silent bool) *memoDraft[V] {
	return &memoDraft[V]{v: v, ref: memoAttrs(v != *new(V), ok, silent), pos: pos, end: end}
}

// storeDraft stores d under k in t in a parse after gen edits, in place of the entry of that key, and
// returns the entry that a lookup finds then.
func storeDraft[V comparable](t *memoTable[V], d *memoDraft[V], k memoKey, gen uint32, positions int) memoHit[V] {
	t.store(d, &k, gen, positions, func(memoHit[V]) bool { return false })
	return t.get(d.pos, &k, gen)
}
