package libgo

import "math"

// memoScan is how many entries of a position's chain a lookup walks before it
// consults the position's hash index. Most positions hold fewer entries (at most
// one per memoized rule, and up to a few dozen in large grammars), so the common
// lookup is a short walk with no hashing; a position that holds more (a rule that
// reads a variable with many distinct values) is indexed, and a lookup costs the
// size of its key instead of the length of the chain, where the keys of the parse are spread
// (Spread Keys in spec/runtime/parsing.md). Measured on the Python and
// DuckDB grammars, a threshold of 8 slowed parsing by 4-10% (building maps for
// positions that a short walk serves), 32 and above by less than the noise. Replacing an
// entry of a long chain still walks the chain to the entry to relink it, which costs its
// position in the chain, one step each; only a store of an existing key does that.
const memoScan = 32

// memoIndex finds the entry of a long chain by the hash of its key. It is open
// addressing over a Go map: the entry for a key lives at its hash or at the next
// free hash above, and entries are never removed (a position is dropped as a
// whole). It only accelerates lookups; the chain stays the list of entries.
type memoIndex[E any] map[uint32]*E

// memoKeyHash hashes a memo key deterministically, so that budgeted costs do not
// vary between runs. Values of types other than the common scalars all hash
// alike and are told apart by the key comparison. silent is the part of the key
// that the engine's missing-token mode adds (MemoKey.MissingSilent in the engine);
// the library has no such mode and passes false. It also returns the number of
// string bytes hashed, which hashing the key of a record of a skip run charges; a
// memo lookup charges nothing for its hash. Keys that are equal as interface
// values have equal hashes. A string that an assignment of a Document parse bound (assigned)
// is hashed by the stamp of the assignment, by which it is compared (identEqual), at a constant cost.
func memoKeyHash(rule, min int32, silent bool, env []any) (h uint64, bytes int) {
	h = 14695981039346656037
	mix := func(x uint64) { h = (h ^ x) * 1099511628211; h ^= h >> 29 }
	mix(uint64(uint32(rule)))
	mix(uint64(uint32(min)))
	if silent {
		mix(1)
	}
	for _, v := range env {
		switch v := v.(type) {
		case nil:
			mix(0)
		case string:
			mix(uint64(len(v)))
			for i := 0; i < len(v); i++ {
				mix(uint64(v[i]))
			}
			bytes += len(v)
		case assigned:
			mix(v.stamp)
		case int:
			mix(uint64(v))
		case int64:
			mix(uint64(v))
		case bool:
			if v {
				mix(1)
			} else {
				mix(0)
			}
		case float64:
			if v != 0 { // +0 and -0 are equal
				mix(math.Float64bits(v))
			}
		default:
			mix(0x9e3779b97f4a7c15)
		}
	}
	return h, bytes
}

// keyHash returns the hash of a memo key by which an index and a join of two chains (joinPairs) find its
// entry: 32 bits of memoKeyHash, which an entry of a Document keeps, and never 0, which says there that
// the hash is not computed yet. It charges nothing: the call paid for the lookup of its key.
func keyHash(rule, min int32, silent bool, env []any) uint32 {
	h, _ := memoKeyHash(rule, min, silent, env)
	return max(uint32(h^h>>32), 1)
}

// probe returns the slot where an entry with hash h is or would be stored, and
// the entry that match accepts there, if any.
func (ix memoIndex[E]) probe(h uint32, match func(*E) bool) (slot uint32, e *E) {
	for slot = h; ; slot++ {
		e = ix[slot]
		if e == nil || match(e) {
			return slot, e
		}
	}
}

// indexAt returns the index of the chain at pos that starts at head, building it
// when the position has none yet. hash returns the hash of the key of an entry.
func indexAt[E any](all *map[int]memoIndex[E], bytes *uint64, pos int, head *E, next func(*E) *E, hash func(*E) uint32) memoIndex[E] {
	if ix := (*all)[pos]; ix != nil {
		return ix
	}
	ix := make(memoIndex[E])
	for e := head; e != nil; e = next(e) {
		slot, _ := ix.probe(hash(e), func(*E) bool { return false })
		ix[slot] = e
	}
	if *all == nil {
		*all = make(map[int]memoIndex[E])
	}
	(*all)[pos] = ix
	*bytes += indexBytes(ix)
	return ix
}

// indexBytes returns the bytes that the index ix and its place in the map of a table's indexes take.
func indexBytes[E any](ix memoIndex[E]) uint64 {
	return uint64(len(ix)+1) * memoIndexEntryBytes
}
