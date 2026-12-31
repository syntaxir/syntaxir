package libgo

import (
	"encoding/json"
	"math"
	"math/bits"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"unicode/utf16"
)

// These tests check the steps of the proof of the keyed hash (spec/proofs/keyed-hash.md): the hash against
// its formula, its two first lemmas for every secret of a small prime, its lemma on the slots on random
// tables and on two that need its constants, and its bound against the mean of random secrets.

// keyedHash is a construction of the proof: the prime p, the number m of hashes, and whether a key has
// two inner values, as in TypeScript, or one, as in Go and the engine.
type keyedHash struct {
	p, m uint64
	pair bool
}

// keyedSecret holds the points and the coefficients of a secret, those with a 2 for the second inner value.
type keyedSecret struct{ x, x2, a, b, a2, b2, c uint64 }

func (k keyedHash) mulAdd(h, m, x uint64) uint64 {
	hi, lo := bits.Mul64(h, m)
	_, r := bits.Div64(hi, lo, k.p)
	return (r + x) % k.p
}

// inner returns the value at the point x of the polynomial of the words of a key.
func (k keyedHash) inner(x uint64, words []uint64) uint64 {
	h := uint64(1)
	for _, w := range words {
		h = k.mulAdd(h, x, w)
	}
	return h
}

// last returns the number below p whose remainder is the hash of a key with the inner values h and h2.
func (k keyedHash) last(s keyedSecret, h, h2 uint64) uint64 {
	u := k.mulAdd(k.mulAdd(s.a, h, s.b), h, s.c)
	if k.pair {
		u = k.mulAdd(k.mulAdd(s.a2, h2, s.b2), h2, u)
	}
	return u
}

func (k keyedHash) hash(s keyedSecret, words []uint64) uint64 {
	var h2 uint64
	if k.pair {
		h2 = k.inner(s.x2, words)
	}
	return 1 + k.last(s, k.inner(s.x, words), h2)%k.m
}

func (k keyedHash) draw(r *rand.Rand) keyedSecret {
	n := func() uint64 { return r.Uint64N(k.p) }
	return keyedSecret{n(), n(), n(), n(), n(), n(), n()}
}

// keyHashes are the keys and secrets of testdata/key_hashes.json with the hashes that the formulas of the
// proof give, computed with exact integers apart from this code. The test of the TypeScript library
// (TestKeyHashesFollowTheProof) reads them too.
type keyHashes struct {
	Keys []struct {
		Rule, Min int32
		Env       []*struct {
			Int, String, Assigned *string
			Bool                  *bool
		}
	}
	Secrets []struct {
		Go               []string
		GoHashes         []uint64
		Typescript       []uint64
		TypescriptHashes []uint64
	}
}

// TestKeyHashesFollowTheProof checks the hash of this package, and the model of both constructions that
// the tests below use, against the hashes of the formulas.
func TestKeyHashesFollowTheProof(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "key_hashes.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want keyHashes
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	if len(want.Keys) == 0 || len(want.Secrets) == 0 {
		t.Fatal("no keys or no secrets")
	}
	number := func(s string) uint64 {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for i, k := range want.Keys {
		var env []any
		goWords := []uint64{uint64(k.Rule), uint64(k.Min)}
		tsWords := slices.Clone(goWords)
		for _, v := range k.Env {
			switch {
			case v == nil:
				env = append(env, nil)
				goWords = append(goWords, 1<<60)
				tsWords = append(tsWords, 1<<30)
			case v.Int != nil:
				n, err := strconv.ParseInt(*v.Int, 10, 64)
				if err != nil {
					t.Fatal(err)
				}
				env = append(env, int(n))
				goWords = append(goWords, uint64(n)>>32, uint64(n)&(1<<32-1))
				if n >= 0 && n < 1<<30 {
					tsWords = append(tsWords, uint64(n))
				} else {
					tsWords = append(tsWords, 1<<30+2, uint64(n)&(1<<22-1), uint64(n)>>22&(1<<22-1), uint64(n>>44+1<<21))
				}
			case v.String != nil:
				b := []byte(*v.String)
				env = append(env, *v.String)
				goWords = append(goWords, uint64(len(b)))
				for first := true; first || len(b) > 0; first = false {
					n := len(b)
					if n >= 8 {
						n = 7
					}
					x := uint64(0)
					for i, c := range b[:n] {
						x |= uint64(c) << (8 * i)
					}
					goWords = append(goWords, x)
					b = b[n:]
				}
				u := utf16.Encode([]rune(*v.String))
				tsWords = append(tsWords, uint64(len(u)))
				for _, c := range u {
					tsWords = append(tsWords, uint64(c))
				}
			case v.Bool != nil:
				b := uint64(0)
				if *v.Bool {
					b = 1
				}
				env = append(env, *v.Bool)
				goWords, tsWords = append(goWords, b), append(tsWords, b)
			default:
				n := number(*v.Assigned)
				env = append(env, assigned{stamp: n})
				goWords = append(goWords, 1<<59|n>>32, n&(1<<32-1))
				tsWords = append(tsWords, 1<<30+3, n&(1<<30-1), n>>30)
			}
		}
		for j, s := range want.Secrets {
			g := keyedSecret{x: number(s.Go[0]), a: number(s.Go[1]), b: number(s.Go[2]), c: number(s.Go[3])}
			if got := (&hashSecret{g.x, g.a, g.b, g.c}).key(k.Rule, k.Min, false, env); uint64(got) != s.GoHashes[i] {
				t.Errorf("key %d, secret %d: the hash is %d, and %d by the formula", i, j, got, s.GoHashes[i])
			}
			if got := (keyedHash{p: hashPrime, m: 1<<32 - 1}).hash(g, goWords); got != s.GoHashes[i] {
				t.Errorf("key %d, secret %d: the hash of the model of Go is %d, and %d by the formula", i, j, got, s.GoHashes[i])
			}
			n := s.Typescript
			ts := keyedSecret{n[0], n[1], n[2], n[3], n[4], n[5], n[6]}
			if got := (keyedHash{p: 1<<31 - 1, m: 1<<30 - 1, pair: true}).hash(ts, tsWords); got != s.TypescriptHashes[i] {
				t.Errorf("key %d, secret %d: the hash of the model of TypeScript is %d, and %d by the formula", i, j, got, s.TypescriptHashes[i])
			}
		}
	}
}

// TestEqualInnerValues checks Lemma 1 for two primes and keys of up to three words: two keys have equal
// inner values at no more points than the words of the longer one, and some two at as many; and at no
// more pairs of points than the square of that.
func TestEqualInnerValues(t *testing.T) {
	for _, p := range []uint64{7, 13} {
		k := keyedHash{p: p}
		keys := [][]uint64{{}}
		for i := 0; len(keys[i]) < 3; i++ {
			for _, w := range []uint64{0, 1, 5, p - 1} {
				keys = append(keys, append(slices.Clone(keys[i]), w))
			}
		}
		reached := map[int]bool{}
		for i, a := range keys {
			for _, b := range keys[:i] {
				words := max(len(a), len(b))
				equal, pairs := 0, 0
				for x := range p {
					if k.inner(x, a) != k.inner(x, b) {
						continue
					}
					equal++
					for x2 := range p {
						if k.inner(x2, a) == k.inner(x2, b) {
							pairs++
						}
					}
				}
				if equal > words || pairs > words*words {
					t.Errorf("p = %d: the keys %v and %v have equal inner values at %d points and %d pairs of points", p, a, b, equal, pairs)
				}
				if equal == words {
					reached[words] = true
				}
			}
		}
		// The keys of one word differ by a constant, so they never have equal inner values, but one of
		// them and the key without words do at one point.
		for words := 1; words <= 3; words++ {
			if !reached[words] {
				t.Errorf("p = %d: no two keys of up to %d words have equal inner values at %d points", p, words, words)
			}
		}
	}
}

// TestRemaindersOfTheHash checks the last part of Lemma 2: among the numbers below p, no hash has more
// than p/m + 1, and some hash has more than p/m, so that the 1/p of the bound is needed.
func TestRemaindersOfTheHash(t *testing.T) {
	for _, k := range []keyedHash{{p: 13, m: 5}, {p: 13, m: 12}, {p: 31, m: 15, pair: true}, {p: 31, m: 7, pair: true}} {
		count := make([]uint64, k.m+1)
		for c := range k.p {
			// The coefficient c alone moves the number before the remainder through every value.
			count[k.hash(keyedSecret{x: 2, x2: 3, a: 4, b: 5, a2: 6, b2: 7, c: c}, []uint64{1, 2})]++
		}
		if count[0] != 0 {
			t.Errorf("p = %d, m = %d: a hash is 0", k.p, k.m)
		}
		if most := slices.Max(count); (most-1)*k.m > k.p || most*k.m <= k.p {
			t.Errorf("p = %d, m = %d: a hash has %d numbers", k.p, k.m, most)
		}
	}
}

// TestThreeHashesAreIndependent checks Lemma 2: over all coefficients, the numbers before the remainder of
// any three keys with different inner values take each triple of values equally often. Four keys with the
// inner values of a rectangle do not (the negative control).
func TestThreeHashesAreIndependent(t *testing.T) {
	const p = 5
	for _, k := range []keyedHash{{p: p}, {p: p, pair: true}} {
		var secrets []keyedSecret
		for i := range uint64(p * p * p * p * p) {
			s := keyedSecret{a: i % p, b: i / p % p, c: i / p / p % p, a2: i / p / p / p % p, b2: i / p / p / p / p}
			if k.pair || s.a2 == 0 && s.b2 == 0 {
				secrets = append(secrets, s)
			}
		}
		var inner [][2]uint64
		for i := range uint64(p * p) {
			if k.pair || i < p {
				inner = append(inner, [2]uint64{i % p, i / p})
			}
		}
		last := make([][]uint64, len(inner)) // by inner value and secret
		for i, h := range inner {
			for _, s := range secrets {
				last[i] = append(last[i], k.last(s, h[0], h[1]))
			}
		}
		for i := range inner {
			for j := range i {
				for l := range j {
					var count [p * p * p]int
					for s := range secrets {
						count[last[i][s]*p*p+last[j][s]*p+last[l][s]]++
					}
					for _, n := range count {
						if n != len(secrets)/len(count) {
							t.Fatalf("pair %v: the inner values %v, %v and %v give the triples %v times", k.pair, inner[i], inner[j], inner[l], count)
						}
					}
				}
			}
		}
		if k.pair {
			for s := range secrets { // (0,0), (1,0), (0,1), (1,1)
				if (last[0][s]+last[p+1][s])%p != (last[1][s]+last[p][s])%p {
					t.Fatal("the hashes of a rectangle of inner values do not determine one another")
				}
			}
		}
	}
}

// slotTable is a cycle of slots, with the hash of the key in each, or 0 where it is free.
type slotTable struct {
	slots []uint64
	taken []uint64
}

func (t *slotTable) next(slot uint64) uint64 { return (slot + 1) % uint64(len(t.slots)) }

// place takes the first free slot from h on and returns the number of slots that it passes.
func (t *slotTable) place(h uint64) (passed int) {
	slot := h
	for t.slots[slot] != 0 {
		slot = t.next(slot)
		passed++
	}
	t.slots[slot] = h
	t.taken = append(t.taken, slot)
	return passed
}

func (t *slotTable) clear() {
	for _, slot := range t.taken {
		t.slots[slot] = 0
	}
	t.taken = t.taken[:0]
}

// passed returns how many entries a search from the hash h passes.
func (t *slotTable) passed(h uint64) (n int) {
	for slot := h; t.slots[slot] != 0; slot = t.next(slot) {
		n++
	}
	return n
}

// run returns the first slot and the length of the run of v.
func (t *slotTable) run(v uint64) (start uint64, n int) {
	if t.slots[v] == 0 {
		return v, 0
	}
	size := uint64(len(t.slots))
	start, n = v, t.passed(v)
	for t.slots[(start+size-1)%size] != 0 {
		start = (start + size - 1) % size
		n++
	}
	return start, n
}

// mostInABlock returns the greatest number of hashes in one of the blocks of b slots from the one before
// blocks before that of v to the one after blocks after it. hashes holds the number of keys by hash.
func mostInABlock(hashes []int, v uint64, b, before, after int) (most int) {
	for block := int(v)/b - before; block <= int(v)/b+after; block++ {
		n := 0
		for i := range b {
			n += hashes[(block*b+i+len(hashes))%len(hashes)]
		}
		most = max(most, n)
	}
	return most
}

// The constants of item 3 of Lemma 3: the blocks before and after that of v.
const blocksBefore, blocksAfter = 8, 3

// TestRunsOfTakenSlots checks Lemma 3 on tables whose hashes come in clusters, for a search from each
// slot: its item 1 with a part of the other keys, and with the searched key before the last ones of them
// or without it.
func TestRunsOfTakenSlots(t *testing.T) {
	const size = 1 << 10
	r := rand.New(rand.NewPCG(3, 4))
	long := 0
	for round := range 200 {
		tab := &slotTable{slots: make([]uint64, size)}
		hashes := make([]int, size) // the keys by hash
		var keys []uint64
		for len(keys) < 50+2*round {
			at := r.Uint64N(size)
			for range 1 + r.IntN(40) {
				keys = append(keys, 1+(at+r.Uint64N(1+uint64(round%30)))%(size-1))
			}
		}
		for _, h := range keys {
			tab.place(h)
			hashes[h]++
		}
		again := &slotTable{slots: make([]uint64, size)}
		for _, i := range r.Perm(len(keys)) {
			again.place(keys[i])
		}
		part := &slotTable{slots: make([]uint64, size)}
		for v := range uint64(size) {
			if (tab.slots[v] != 0) != (again.slots[v] != 0) {
				t.Fatalf("round %d: slot %d is taken in one order of the keys only", round, v)
			}
			start, run := tab.run(v)
			if v != 0 && v%8 == 0 { // no hash is 0
				order := r.Perm(len(keys))
				before := r.IntN(len(keys) + 1)
				all := before + r.IntN(len(keys)+1-before)
				for _, i := range order[:before] {
					part.place(keys[i])
				}
				without := part.passed(v)
				with := part.place(v)
				for _, i := range order[before:all] {
					part.place(keys[i])
				}
				part.clear()
				// A search for the key finds it in the slot that it took, whatever came after it.
				if without > run || with > run {
					t.Fatalf("round %d: a search from %d passes %d entries without its key and %d with it, more than the run of %d", round, v, without, with, run)
				}
			}
			keysIn := 0
			for i := range run {
				if keysIn += hashes[(start+uint64(i))%size]; keysIn < i+1 {
					t.Fatalf("round %d: %d keys have their hashes in the first %d slots of the run at %d", round, keysIn, i+1, start)
				}
			}
			for b := 1; 4*b <= run; b *= 2 {
				if run >= 8*b {
					continue
				}
				long++
				if most := mostInABlock(hashes, v, b, blocksBefore, blocksAfter); 4*most < 3*b {
					t.Fatalf("round %d: the run of %d slots around %d has at most %d hashes in a block of %d", round, run, v, most, b)
				}
			}
		}
	}
	if long < 10_000 {
		t.Errorf("only %d slots lie in runs of 4 slots or more", long)
	}
}

// TestBlocksOfTheLemmaAreNeeded shows that no constant of item 3 of Lemma 3 can be less, on tables made
// for each: the 8th block before, the 3rd after, and 3b/4, which no number above the next whole one can
// replace.
func TestBlocksOfTheLemmaAreNeeded(t *testing.T) {
	const size, b = 1 << 12, 64
	const s = 16*b + b - 1 // the last slot of a block
	cases := []struct {
		name          string
		at            map[uint64]int // the number of keys by hash
		v             uint64
		length        int
		before, after int // one block less than the lemma has
		most          int // in the blocks of the lemma
	}{
		// Every key has the hash s, and v is the last slot of the run.
		{"8 before", map[uint64]int{s: 8*b - 1}, s + 8*b - 2, 8*b - 1, blocksBefore - 1, blocksAfter, 8*b - 1},
		// The first three blocks of the run hold less than 3b/4 hashes each, the fourth more.
		{"3 after", map[uint64]int{s: 47, s + 1: 47, s + 1 + b: 47, s + 1 + 2*b: 52, s + 1 + 3*b: 63}, s, 4 * b, blocksBefore, blocksAfter - 1, 52},
		// The four blocks share 3b + 1 hashes as evenly as they can.
		{"3b/4", map[uint64]int{s: 48, s + 1: 48, s + 1 + b: 48, s + 1 + 2*b: 49, s + 1 + 3*b: 63}, s, 4 * b, blocksBefore, blocksAfter, 3*b/4 + 1},
	}
	for _, c := range cases {
		tab := &slotTable{slots: make([]uint64, size)}
		hashes := make([]int, size)
		for h, n := range c.at {
			hashes[h] = n
			for range n {
				tab.place(h)
			}
		}
		if start, n := tab.run(c.v); start != s || n != c.length {
			t.Errorf("%s: the run of %d starts at %d and has %d slots, want %d and %d", c.name, c.v, start, n, s, c.length)
		}
		most := mostInABlock(hashes, c.v, b, blocksBefore, blocksAfter)
		if most != c.most || 4*most < 3*b {
			t.Errorf("%s: a block has at most %d hashes, want %d", c.name, most, c.most)
		}
		if fewer := mostInABlock(hashes, c.v, b, c.before, c.after); c.name != "3b/4" && 4*fewer >= 3*b {
			t.Errorf("%s: one of the blocks but the last has %d hashes, so the table does not need the last", c.name, fewer)
		}
		if c.name != "8 before" && most >= b {
			t.Errorf("%s: a block has %d hashes, as many as its slots", c.name, most)
		}
	}
}

// TestMeanOfASearchIsWithinTheBound compares the mean number of entries that a search passes under random
// secrets with the bound of the theorem, for few hashes, so that keys do meet. Under secrets with the
// point for which the keys are chosen the mean is above it (the negative control). The mean of random
// secrets lies far below the bound, so the test does not show that the constants 9, 32 and 96 of the
// theorem are the least possible, and would find a wrong one only if it were much too small.
func TestMeanOfASearchIsWithinTheBound(t *testing.T) {
	const m, point = 1<<16 - 1, 5
	r := rand.New(rand.NewPCG(5, 6))
	tab := &slotTable{slots: make([]uint64, m+1)}
	for _, k := range []keyedHash{{p: hashPrime, m: m}, {p: 1<<31 - 1, m: m, pair: true}} {
		for _, n := range []int{64, 256, 1024} {
			keys := map[string][][]uint64{}
			for i := range uint64(n + 1) {
				keys["counting"] = append(keys["counting"], []uint64{1, 0, i})
				keys["grid"] = append(keys["grid"], []uint64{1, 0, i / 32, i % 32})
				keys["chosen"] = append(keys["chosen"], []uint64{1, 0, i, (uint64(n) - i) * point})
			}
			mean := func(keys [][]uint64, draw func() keyedSecret) float64 {
				rounds := 1 << 17 / n
				sum := 0
				for range rounds {
					s := draw()
					for _, w := range keys[1:] {
						tab.place(k.hash(s, w))
					}
					sum += tab.passed(k.hash(s, keys[0]))
					tab.clear()
				}
				return float64(sum) / float64(rounds)
			}
			delta := 4 / float64(k.p)
			if k.pair {
				delta *= delta
			}
			alpha, met := float64(n)*(1/float64(m)+1/float64(k.p)), float64(n)*delta
			bound := 32*met + alpha*(9+96*(1+met)*math.Log2(float64(n))/((0.5-alpha)*(0.5-alpha)))
			for _, name := range []string{"counting", "grid", "chosen"} {
				got := mean(keys[name], func() keyedSecret { return k.draw(r) })
				t.Logf("pair %v, %d %s keys: mean %.4f, bound %.2f", k.pair, n, name, got, bound)
				if got > bound {
					t.Errorf("pair %v, %d %s keys: a search passes %.4f entries in the mean, more than %.2f", k.pair, n, name, got, bound)
				}
			}
			known := mean(keys["chosen"], func() keyedSecret {
				s := k.draw(r)
				s.x, s.x2 = point, point
				return s
			})
			if known < float64(n) || known <= bound {
				t.Errorf("pair %v: a search passes %.4f of %d keys chosen for the point, bound %.2f", k.pair, known, n, bound)
			}
		}
	}
}
