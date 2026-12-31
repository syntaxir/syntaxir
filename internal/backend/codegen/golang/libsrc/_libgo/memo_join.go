package libgo

// joinPairs calls join(i, j) for each key that both the entry a[i] and the entry b[j] have: the entries
// of two positions that a deletion makes one (memo.splice). The entries of a have distinct keys, and so do
// those of b; join may set the two elements to nil. hash returns the hash of the key of an entry, and same
// reports whether two entries have the same key, which joinPairs asks only where the hashes are equal.
// Where one side has at most memoScan entries, it compares at most memoScan hashes for each entry of the
// other. Longer sides meet by their hashes in a map, at a few steps for each entry while few of the keys
// have equal or neighboring hashes. A text can be written so that many of them do, and then an entry of
// the longer side passes up to every entry of the shorter one.
func joinPairs[E any](a, b []*E, hash func(*E) uint32, same func(x, y *E) bool, join func(i, j int)) {
	small, large, swapped := a, b, false
	if len(small) > len(large) {
		small, large, swapped = b, a, true
	}
	pair := func(s, l int) {
		if swapped {
			s, l = l, s
		}
		join(s, l)
	}
	if len(small) == 0 {
		return
	}
	if len(small) <= memoScan {
		for l, y := range large {
			h := hash(y)
			for s, x := range small {
				if x != nil && hash(x) == h && same(x, y) {
					pair(s, l)
					break
				}
			}
		}
		return
	}
	// The places of the entries of the smaller side by hash, with open addressing as in memoIndex.
	places := make(map[uint32]int, len(small))
	for s, x := range small {
		slot := hash(x)
		for {
			if _, taken := places[slot]; !taken {
				break
			}
			slot++
		}
		places[slot] = s
	}
	for l, y := range large {
		h := hash(y)
		for slot := h; ; slot++ {
			s, ok := places[slot]
			if !ok {
				break
			}
			if x := small[s]; x != nil && hash(x) == h && same(x, y) {
				pair(s, l)
				break
			}
		}
	}
}
