package state

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// joinKey is a key of the entries of TestSpliceKeepsOneEntryOfEachKey: a rule and the value of its
// variable, a string that an assignment bound if stamp is not 0.
type joinKey struct {
	rule  int32
	s     string
	stamp uint64
	// inserting is MemoKey.MissingSilent.
	inserting bool
}

// joinCopy is what an entry holds besides its key: far tells the side of the deletion where it stood.
type joinCopy struct {
	far     int32
	silent  bool
	present uint32
}

// TestSpliceKeepsOneEntryOfEachKey checks the chain that a deletion makes of the entries at its start and
// at its end against the rule of memo.splice, with few and many entries on each side, keys of both kinds of
// strings, different keys of one hash, and present sets that an entry keeps in place and in its rare part.
func TestSpliceKeepsOneEntryOfEachKey(t *testing.T) {
	t.Parallel()
	const start, end = 3, 8
	rng := rand.New(rand.NewPCG(3, 5))
	sizes := []int{0, 1, 5, memoScan, memoScan + 1, 90}
	joined := 0
	for step := range 800 {
		m := NewDocumentMemo()
		sides := [2]map[joinKey]joinCopy{{}, {}}
		for side, pos := range []int32{start, end} {
			head := m.need(int(pos), 10)
			for n := sizes[rng.IntN(len(sizes))]; len(sides[side]) < n; {
				text := rng.IntN(20)
				k := joinKey{rule: int32(rng.IntN(4)), s: strings.Repeat("a", 40) + fmt.Sprint(text), inserting: rng.IntN(4) == 0}
				if n := rng.IntN(3); n > 0 {
					k.stamp = uint64(2*text + n) // no two assignments share a stamp
				}
				if _, ok := sides[side][k]; ok {
					continue
				}
				c := joinCopy{far: int32(100 * (side + 1)), silent: rng.IntN(2) == 0, present: uint32(rng.IntN(4)) << (15 * rng.IntN(2))}
				sides[side][k] = c
				e := m.Alloc()
				var v any = k.s
				if k.stamp != 0 {
					v = assigned{k.s, k.stamp}
				}
				setKey(e, MemoKey{Rule: int(k.rule), MissingSilent: k.inserting, Env: []any{v}})
				e.End, e.From, e.Examined, e.Far = pos, pos, uint32(pos), c.far
				e.silent = c.silent
				e.setPresent(m, c.present)
				if step%3 == 0 {
					e.ext(m).hash = 1 // as if every key had this hash
				}
				e.Next, *head = *head, e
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
		m.Splice([]DocEdit{{Start: start, End: end, Delta: start - end}})
		got := 0
		for e := *m.need(start, 10); e != nil; e = e.Next {
			got++
			k := joinKey{rule: e.Rule}
			switch v := e.EnvKey()[0].(type) {
			case string:
				k.s = v
			case assigned:
				k.s, k.stamp = v.s, v.stamp
			}
			k.inserting = e.missingSilent
			if c := (joinCopy{e.Far, e.silent, e.Present()}); c != want[k] || e.End != start || e.Vgen() != 1 {
				t.Fatalf("step %d: %v is %+v, ends at %d and accounts for %d edits; want %+v, %d and 1", step, k, c, e.End, e.Vgen(), want[k], start)
			}
		}
		if got != len(want) {
			t.Fatalf("step %d: %d entries of %d keys", step, got, len(want))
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
	m := NewDocumentMemo()
	for pos := range int32(text) {
		head := m.need(int(pos), text)
		for rule := range int32(rules) {
			k := joinKey{rule: rule}
			e := m.Alloc()
			var v any = "a"
			setKey(e, MemoKey{Rule: int(k.rule), MissingSilent: k.inserting, Env: []any{v}})
			e.End, e.From, e.Examined = pos, pos, uint32(pos)
			e.Next, *head = *head, e
		}
	}
	var log []DocEdit
	for step := range PendingEditLimit {
		log = append(log, DocEdit{Start: 0, End: 1, Delta: -1})
		m.Splice(log)
		n := 0
		for e := *m.need(0, text); e != nil; e = e.Next {
			if n++; e.x == nil || e.x.hash != keyHash(e.Rule, e.Min, false, e.EnvKey()) {
				t.Fatalf("deletion %d: an entry that a join compared does not keep the hash of its key", step)
			}
		}
		if n != rules {
			t.Fatalf("deletion %d: %d entries of %d rules", step, n, rules)
		}
	}
}
