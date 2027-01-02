package libgo

import (
	"maps"
	"math"
	"math/bits"
	"math/rand/v2"
	"sync"
)

// memoScan is how many entries of a position's chain a lookup walks before it
// consults the position's hash index. In a parse from scratch most positions hold
// fewer entries (at most one per memoized rule and level, and up to 30 on the test
// texts of large grammars), so the common lookup is a short walk with no hashing. A
// position holds more under a rule that reads a variable with many distinct values,
// and in a Document of a large grammar, which memoizes more rules (up to 256 on those
// texts). It is indexed, and a lookup costs the size of its key times the search
// factor in expectation, instead of the length of the chain (Searches by Hash in
// spec/runtime/parsing.md). Measured on the Python and DuckDB grammars, a threshold
// of 8 slowed parsing by 4-10% (building maps for positions that a short walk serves),
// 32 and above by less than the noise. Replacing an entry of a long chain still walks
// the chain to the entry to relink it, which costs its position in the chain, one step
// each; only a store of an existing key does that.
const memoScan = 32

// memoIndex finds the entry of a long chain by the hash of its key. It is open
// addressing over a Go map: the entry for a key lives at its hash or at the next
// free hash above, and entries are never removed (a position is dropped as a
// whole). It only accelerates lookups; the chain stays the list of entries.
type memoIndex[E comparable] map[uint32]E

// hashPrime is the modulus of the hash of a key, the prime 2^61-1.
const hashPrime = 1<<61 - 1

// hashSecret holds the numbers below hashPrime that the hash of a key depends on: the point at which
// the words of the key, as the coefficients of a polynomial, are evaluated, and the coefficients of the
// polynomial that ends the hash of a memo key. They are drawn at random, so that nobody can choose
// a text for keys that collide.
type hashSecret struct {
	point   uint64
	a, b, c uint64
}

// drawHashSecret draws a secret from the source of math/rand/v2, which the Go runtime seeds from the
// system.
func drawHashSecret() *hashSecret {
	return &hashSecret{rand.Uint64N(hashPrime), rand.Uint64N(hashPrime), rand.Uint64N(hashPrime), rand.Uint64N(hashPrime)}
}

// processSecret returns the secret of the process. The first key that is hashed draws it, and it never
// changes, since the entries of a Document keep their hashes from parse to parse.
//
// Nothing that a parse reports may depend on it: a hash decides only which entries and records of other
// keys a search passes, and passing one counts no unit and no memory.
var processSecret = sync.OnceValue(drawHashSecret)

// mulAdd returns h*m + x modulo hashPrime, below hashPrime. The arguments are below 2^61.
func mulAdd(h, m, x uint64) uint64 {
	hi, lo := bits.Mul64(h, m)
	// 2^61 is 1 modulo hashPrime, so the bits above the 61st add to those below.
	s := lo&hashPrime + (hi<<3 | lo>>61) + x
	s = s&hashPrime + s>>61
	if s >= hashPrime {
		s -= hashPrime
	}
	return s
}

// The words that stand for no value of the common types. The first word of an int, a string or a bool is
// below them.
const (
	hashNil      = 1 << 60
	hashOther    = 1<<60 + 1
	hashAssigned = 1 << 59 // with the high half of the stamp
)

// memoKeyHash hashes a memo key with the secret s to a number below hashPrime. The words of the key are
// the coefficients of a polynomial, whose value at the secret point is the hash. The keys of one rule
// differ in their words where they differ, since the type of each variable is fixed, so two of them have
// equal hashes at no more points than the number of their words. Values of types other than the common
// scalars, which no variable holds, all hash alike and are told apart by the key comparison. silent is
// the part of the key that the engine's missing-token mode adds (MemoKey.MissingSilent in the engine);
// the library has no such mode and passes false. Keys that are equal as interface values have equal
// hashes. A string that an assignment of a Document parse bound (assigned) is hashed by the stamp of the
// assignment, by which it is compared (identEqual), at a constant cost.
func (s *hashSecret) memoKeyHash(rule, min int32, silent bool, env []any) uint64 {
	h := uint64(1) // the first coefficient, so that no words are the end of others
	add := func(x uint64) { h = mulAdd(h, s.point, x) }
	halves := func(mark, x uint64) { add(mark | x>>32); add(x & (1<<32 - 1)) }
	add(uint64(uint32(rule)))
	m := uint64(uint32(min))
	if silent {
		m |= 1 << 32
	}
	add(m)
	for _, v := range env {
		switch v := v.(type) {
		case nil:
			add(hashNil)
		case string:
			// The length and then seven bytes to a word.
			add(uint64(len(v)))
			for ; len(v) >= 8; v = v[7:] {
				add((uint64(v[0]) | uint64(v[1])<<8 | uint64(v[2])<<16 | uint64(v[3])<<24 |
					uint64(v[4])<<32 | uint64(v[5])<<40 | uint64(v[6])<<48 | uint64(v[7])<<56) & (1<<56 - 1))
			}
			x := uint64(0)
			for i := range len(v) {
				x |= uint64(v[i]) << (8 * i)
			}
			add(x)
		case assigned:
			halves(hashAssigned, v.stamp)
		case int:
			halves(0, uint64(v))
		case int64:
			halves(0, uint64(v))
		case bool:
			if v {
				add(1)
			} else {
				add(0)
			}
		case float64:
			if v == 0 { // +0 and -0 are equal
				v = 0
			}
			halves(0, math.Float64bits(v))
		default:
			add(hashOther)
		}
	}
	return h
}

// keyHash returns the hash of a memo key by which an index and a join of two chains (joinPairs) find its
// entry, and the records of a run site: 32 bits, which an entry of a Document keeps, and never 0, which
// says there that the hash is not computed yet. It charges nothing: the call paid for the lookup of its
// key.
func keyHash(rule, min int32, silent bool, env []any) uint32 {
	return processSecret().key(rule, min, silent, env)
}

// key is keyHash with the secret s.
func (s *hashSecret) key(rule, min int32, silent bool, env []any) uint32 {
	return s.spread(s.memoKeyHash(rule, min, silent, env))
}

// spread maps the hash h below hashPrime to the numbers from 1 to 2^32-1 by a polynomial of degree 2
// with secret coefficients. The images of any three hashes are independent, which bounds how many
// entries lie in the slots next to each other that a search of an index walks (memoIndex.probe).
func (s *hashSecret) spread(h uint64) uint32 {
	return uint32(1 + mulAdd(mulAdd(s.a, h, s.b), h, s.c)%(1<<32-1))
}

// probe returns the slot where an entry with hash h is or would be stored, and
// the entry that match accepts there, if any.
func (ix memoIndex[E]) probe(h uint32, match func(E) bool) (slot uint32, e E) {
	var none E
	for slot = h; ; slot++ {
		e = ix[slot]
		if e == none || match(e) {
			return slot, e
		}
	}
}

// indexAt returns the index of the chain at pos that starts at head, building it
// when the position has none yet. hash returns the hash of the key of an entry.
func indexAt[E comparable](all *map[int]memoIndex[E], bytes *uint64, pos int, head E, next func(E) E, hash func(E) uint32) memoIndex[E] {
	if ix := (*all)[pos]; ix != nil {
		return ix
	}
	ix := make(memoIndex[E])
	var none E
	for e := head; e != none; e = next(e) {
		slot, _ := ix.probe(hash(e), func(E) bool { return false })
		ix[slot] = e
	}
	if *all == nil {
		*all = make(map[int]memoIndex[E])
	}
	(*all)[pos] = ix
	*bytes += indexBytes(ix)
	return ix
}

// mapRoomKept is the number of entries for which a map that a prune empties keeps its room in any case
// (roomAtPrune): the number of position units that a parse commits, at the least, between two prunes.
const mapRoomKept = 1024

// roomAtPrune bounds the room of a map from positions, which held held entries before a prune. A map keeps the
// room of the most entries that it ever held. room is the largest number of entries that the map had at the
// prunes since it was made; roomAtPrune returns that number with this prune, and whether the prune is to go on
// with a new map, to which it copies the entries that stay.
//
// It is to do so if the room is more than four times what the map held and more than mapRoomKept. The copy is
// paid by the entries that the prunes dropped: at least three of four of the room went since the map
// held them, and less than one of four is copied, so each entry dropped pays for less than a third of one
// copied, and pays once. A stream allocates no map in its prunes unless an element stored more than mapRoomKept entries.
func roomAtPrune(room, held int) (int, bool) {
	room = max(room, held)
	return room, room > mapRoomKept && room > 4*held
}

// pruneIndexes drops the indexes in all of the positions from floor to before pos, the new floor of the memo, for
// a prune of the memo; there are none before floor. room is that of prunePositions, whose steps it returns.
func pruneIndexes[E comparable](all *map[int]memoIndex[E], bytes *uint64, room *int, floor, pos int) (steps int) {
	return prunePositions(all, room, floor, pos, func(ix memoIndex[E]) { *bytes -= min(*bytes, indexBytes(ix)) })
}

// prunePositions drops the entries in all of the positions from floor to before pos and passes each to drop;
// there are none before floor. room is the largest number of entries that all had at a prune since it was made
// (roomAtPrune).
//
// It looks at the positions one by one, or walks the map if its room is less, so its steps, which it returns, are
// at most the input committed since the last prune, however many entries stay. The new map that roomAtPrune may
// ask for is paid by the entries dropped.
func prunePositions[E any](all *map[int]E, room *int, floor, pos int, drop func(E)) (steps int) {
	if *all == nil {
		return 0
	}
	var anew bool
	*room, anew = roomAtPrune(*room, len(*all))
	if pos-floor < *room {
		for at := floor; at < pos && len(*all) > 0; at++ {
			steps++
			if x, ok := (*all)[at]; ok {
				drop(x)
				delete(*all, at)
			}
		}
	} else {
		steps += *room
		for at, x := range *all {
			if at < pos {
				drop(x)
				delete(*all, at)
			}
		}
	}
	if anew {
		kept := make(map[int]E, len(*all))
		maps.Copy(kept, *all)
		steps += len(kept)
		*all, *room = kept, 0
	}
	return steps
}

// indexBytes returns the bytes that the index ix and its place in the map of a table's indexes take.
func indexBytes[E comparable](ix memoIndex[E]) uint64 {
	return uint64(len(ix)+1) * memoIndexEntryBytes
}
