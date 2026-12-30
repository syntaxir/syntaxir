package libgo

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// joinKey is a key of the entries of TestSpliceKeepsOneEntryOfEachKey: a rule and the value of its
// variable, a string that an assignment bound if stamp is not 0.
type joinKey struct {
	rule  int32
	s     string
	stamp uint64
}

// joinCopy is what an entry holds besides its key: far tells the side of the deletion where it stood.
type joinCopy struct {
	far     int32
	silent  bool
	present uint32
}

// storeJoinCopy stores the entry c under the key k at pos, where it examined no input.
func storeJoinCopy(m *memoTable[*valueimpl.Node], pos int, k joinKey, c joinCopy) memoHit[*valueimpl.Node] {
	var v any = k.s
	if k.stamp != 0 {
		v = assigned{k.s, k.stamp}
	}
	d := draftAt[*valueimpl.Node](pos, nil, true, pos, c.silent)
	d.examine(false, pos)
	d.setExpected(int(c.far), nil)
	d.present = c.present
	return storeDraft(m, d, memoKey{rule: k.rule, env: []any{v}}, 0, 0)
}

// TestSpliceKeepsOneEntryOfEachKey checks the chain that a deletion makes of the entries at its start and
// at its end against the rule of memo.splice, with few and many entries on each side, keys of both kinds of
// strings, different keys of one hash, and present sets that an entry keeps in its cell and in its extension.
func TestSpliceKeepsOneEntryOfEachKey(t *testing.T) {
	t.Parallel()
	const start, end = 3, 8
	rng := rand.New(rand.NewPCG(3, 5))
	sizes := []int{0, 1, 5, memoScan, memoScan + 1, 90}
	joined := 0
	for step := range 800 {
		m := &memoTable[*valueimpl.Node]{doc: &docSlots[uint64]{}}
		sides := [2]map[joinKey]joinCopy{{}, {}}
		for side, pos := range []int32{start, end} {
			for n := sizes[rng.IntN(len(sizes))]; len(sides[side]) < n; {
				text := rng.IntN(20)
				k := joinKey{rule: int32(rng.IntN(4)), s: strings.Repeat("a", 40) + fmt.Sprint(text)}
				if n := rng.IntN(3); n > 0 {
					k.stamp = uint64(2*text + n) // no two assignments share a stamp
				}
				if _, ok := sides[side][k]; ok {
					continue
				}
				c := joinCopy{far: int32(100 * (side + 1)), silent: rng.IntN(2) == 0, present: uint32(rng.IntN(4)) << (15 * rng.IntN(2))}
				sides[side][k] = c
				e := storeJoinCopy(m, int(pos), k, c)
				if step%3 == 0 {
					e.ext().hash = 1 // as if every key had this hash
				}
			}
		}
		want := map[joinKey]joinCopy{}
		for k, a := range sides[0] {
			want[k] = a
		}
		for k, b := range sides[1] {
			b.far -= end - start // the edit moves it with the entry
			if a, ok := want[k]; ok {
				joined++
				present := a.present | b.present
				if b.silent && !a.silent {
					b = a
				}
				b.present = present
			}
			want[k] = b
		}
		live, retired := m.counts()
		cells := live + retired
		spliceMemo(m, []documentEdit{newDocumentEdit(start, end, start-end, start-end)})
		got := 0
		m.each(func(e memoHit[*valueimpl.Node]) {
			got++
			key := e.key()
			k := joinKey{rule: key.rule}
			switch v := key.env[0].(type) {
			case string:
				k.s = v
			case assigned:
				k.s, k.stamp = v.s, v.stamp
			}
			if c := (joinCopy{int32(e.far()), e.silent(), e.present()}); c != want[k] || e.pos != start || e.end() != start || e.vgen() != 1 {
				t.Fatalf("step %d: %v at %d is %+v, ends at %d and accounts for %d edits; want %+v, %d and 1", step, k, e.pos, c, e.end(), e.vgen(), want[k], start)
			}
		})
		if got != len(want) {
			t.Fatalf("step %d: %d entries of %d keys", step, got, len(want))
		}
		if live, retired := m.counts(); live+retired != cells {
			t.Fatalf("step %d: %d entries and %d retired cells of %d", step, live, retired, cells)
		}
	}
	if joined < 1000 {
		t.Fatalf("%d pairs met", joined)
	}
}

// TestDeletionsKeepOneHashedEntryOfEachKey checks that deletions at one position, without a parse between
// them, leave one entry of each key there, which keeps the hash of its key for the next of them.
func TestDeletionsKeepOneHashedEntryOfEachKey(t *testing.T) {
	t.Parallel()
	const text, rules = 200, 3
	m := &memoTable[*valueimpl.Node]{doc: &docSlots[uint64]{}}
	for pos := range int32(text) {
		for rule := range int32(rules) {
			storeJoinCopy(m, int(pos), joinKey{rule: rule, s: "a"}, joinCopy{far: pos})
		}
	}
	var log []documentEdit
	for step := range pendingEditLimit {
		log = append(log, newDocumentEdit(0, 1, -1, -1))
		spliceMemo(m, log)
		n := 0
		m.each(func(e memoHit[*valueimpl.Node]) {
			if e.pos != 0 {
				return
			}
			k := e.key()
			if n++; e.ext() == nil || e.ext().hash != k.hash() {
				t.Fatalf("deletion %d: an entry that a join compared does not keep the hash of its key", step)
			}
		})
		if n != rules {
			t.Fatalf("deletion %d: %d entries of %d rules", step, n, rules)
		}
	}
}

// TestTableDoesNotShowTheHashSecret checks that a table whose chains are indexed and joined is the same
// under three secrets, of which the last gives every key one hash: the cells of the chains in their order,
// the retired cells in the order in which stores take them, and the bytes that the table counts and
// reserves. It is not parallel, since it sets the secret of the process.
func TestTableDoesNotShowTheHashSecret(t *testing.T) {
	const start, end, keys = 3, 8, 3 * memoScan
	run := func(s *hashSecret) (seen []string) {
		old := processSecret
		processSecret = func() *hashSecret { return s }
		defer func() { processSecret = old }()
		m := &memoTable[*valueimpl.Node]{doc: &docSlots[uint64]{}}
		see := func() {
			chains := fmt.Sprint(m.doc.n, m.tableBytes(), m.reserved())
			m.each(func(e memoHit[*valueimpl.Node]) {
				k := e.key()
				chains += fmt.Sprintf(" %d:%d(%d %v %v %d)", e.pos, e.r, k.rule, k.env, e.silent(), e.present())
			})
			for _, r := range m.free {
				for chains += " free"; r != 0; r = memoRef(m.cells.at(r).key & memoRefMask) {
					chains += fmt.Sprint(" ", r)
				}
			}
			seen = append(seen, chains)
		}
		key := func(i, side int) joinKey {
			k := joinKey{rule: int32(i % 3), s: fmt.Sprint(i + side*keys/2)} // half of the keys at both positions
			if i%2 == 0 {
				k.stamp = uint64(i + side*keys/2 + 1)
			}
			return k
		}
		for side, pos := range []int{start, end} {
			for i := range keys {
				storeJoinCopy(m, pos, key(i, side), joinCopy{far: 10, silent: (i+side)%3 == 0, present: 1 << (i % 20)})
			}
			for i := range keys / 2 { // stores that find their keys through the index
				storeJoinCopy(m, pos, key(2*i, side), joinCopy{far: 10})
			}
			see()
		}
		spliceMemo(m, []documentEdit{newDocumentEdit(start, end, start-end, start-end)})
		see()
		if live, _ := m.counts(); live != keys+keys/2 {
			t.Fatalf("%d entries of %d keys after the join", live, keys+keys/2)
		}
		for i := range keys {
			storeJoinCopy(m, start, key(i, 1), joinCopy{far: 10})
		}
		see()
		return seen
	}
	want := run(fixedSecret(1<<40 + 7))
	for _, s := range []*hashSecret{fixedSecret(1<<60 + 12345), {}} {
		for i, got := range run(s) {
			if got != want[i] {
				t.Errorf("the secret %v, table %d:\n%s\nwant\n%s", *s, i, got, want[i])
			}
		}
	}
}
