//go:build !sxir_budget_controls_reference

package state

import (
	"fmt"
	"math"
	"math/rand"
	"reflect"
	goruntime "runtime"
	"testing"
	"time"

	"syntaxir.dev/sxir/pkg/runtime"
)

// TestMemoKeptByEntry checks the two forms of the slots of the engine's memo against a model of its
// entries, on the path of a parse with controls and on that of one without. A table that holds
// threshold entries only holds one slot for each position with an entry and counts a slot and a map
// entry for each, as the library of generated Go parsers does; a prune drops those before the new
// base; and the first store of a memoized rule, also at the start of a threshold entry, gives every
// position its slot, counts the slots alone and keeps the hash indexes of the long chains.
func TestMemoKeptByEntry(t *testing.T) {
	for _, c := range []struct{ budgeted, marked bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		budgeted := c.budgeted
		t.Run(fmt.Sprintf("budgeted=%t/marked=%t", budgeted, c.marked), func(t *testing.T) {
			rng := rand.New(rand.NewSource(1))
			table := NewMemoTable()
			p := memoStorageParser(table, runtime.Limits{Compute: 1 << 40})
			if !budgeted {
				p.Control = nil
			}
			// slotBytes is what Memory counts for the slots in either form.
			slotBytes := func() uint64 {
				bare := *table
				bare.few, bare.MemBytes = entrySlots[*MemoEntry]{}, 0
				return table.ChargedBytes() - bare.ChargedBytes()
			}
			model := map[[2]int]*MemoEntry{}
			positions := map[int]bool{}
			put := func(rule, pos int, threshold bool) {
				t.Helper()
				e := table.Alloc()
				if kept := p.MemoPut(MemoKey{Rule: rule, Pos: pos, Threshold: threshold}, e); kept != e {
					t.Fatalf("the store of rule %d at %d kept another entry", rule, pos)
				}
				model[[2]int{rule, pos}] = e
				positions[pos] = true
			}
			check := func(when string) {
				t.Helper()
				for k, e := range model {
					if got, _ := p.MemoGet(MemoKey{Rule: k[0], Pos: k[1]}); got != e {
						t.Fatalf("%s: the lookup of rule %d at %d returns %p, want %p", when, k[0], k[1], got, e)
					}
				}
				seen := 0
				last := -1
				table.EachAt(func(pos int, e *MemoEntry) {
					if pos < last {
						t.Fatalf("%s: EachAt passes position %d after %d", when, pos, last)
					}
					last = pos
					seen++
				})
				if seen != len(model) {
					t.Fatalf("%s: EachAt passes %d entries, want %d", when, seen, len(model))
				}
			}
			floor := 0
			for round := 0; round < 30; round++ {
				for i := 0; i < 20; i++ {
					pos := floor + rng.Intn(100_000)
					p.thrMark(pos)
					rules := 1
					if rng.Intn(8) == 0 {
						rules = 3 * memoScan
					}
					for rule := 0; rule < rules; rule++ {
						put(rule, pos, true)
					}
				}
				check(fmt.Sprint("round ", round))
				if len(table.Slots) != 0 || len(table.few.heads) != len(positions) {
					t.Fatalf("round %d: %d slots by entry and %d by position for %d positions", round, len(table.few.heads), len(table.Slots), len(positions))
				}
				if want := uint64(len(positions)) * (memoSlotBytes + entryPlaceBytes); slotBytes() != want {
					t.Fatalf("round %d: the table counts %d bytes for its slots, want %d", round, slotBytes(), want)
				}
				floor += rng.Intn(60_000)
				table.Prune(floor)
				for k := range model {
					if k[1] < floor {
						if got, _ := p.MemoGet(MemoKey{Rule: k[0], Pos: k[1]}); got != nil {
							t.Fatalf("round %d: the entry of rule %d at %d, before the base %d, is still found", round, k[0], k[1], floor)
						}
						delete(model, k)
						delete(positions, k[1])
					}
				}
				check(fmt.Sprint("after the prune of round ", round))
				if want := uint64(len(positions)) * (memoSlotBytes + entryPlaceBytes); slotBytes() != want {
					t.Fatalf("round %d: after the prune the table counts %d bytes for its slots, want %d", round, slotBytes(), want)
				}
			}
			// The first store of a memoized rule makes the table dense.
			top := 0
			for pos := range positions {
				top = max(top, pos)
			}
			if !c.marked {
				top += 10
			}
			indexes, indexBytes := len(table.Index), table.IndexBytes
			if indexes == 0 {
				t.Fatal("no chain is long enough for a hash index")
			}
			put(-1, top, false)
			if table.few.used() || len(table.Slots) != top-floor+1 || len(table.Index) != indexes || table.IndexBytes != indexBytes {
				t.Fatalf("the store of a memoized rule left %d slots by position (by entry: %t) and %d hash indexes of %d bytes, want %d slots and the %d indexes of %d bytes", len(table.Slots), table.few.used(), len(table.Index), table.IndexBytes, top-floor+1, indexes, indexBytes)
			}
			if want := uint64(len(table.Slots)) * memoSlotBytes; slotBytes() != want {
				t.Fatalf("the dense table counts %d bytes for its slots, want %d", slotBytes(), want)
			}
			check("dense")
		})
	}
}

// TestMemoPruneSteps counts the steps that the prunes of the engine's memo take in its maps: the map of the
// slots by entry and that of the hash indexes of the long chains. A walk over a map takes a step for each entry
// that it has room for, the most that it held since it was made. After one element with many of them the
// prunes of the rest walk no more than its stores and its input ask for.
func TestMemoPruneSteps(t *testing.T) {
	const window, prunes, long = 1024, 1000, 5000
	table := NewMemoTable()
	p := memoStorageParser(table, runtime.Limits{Compute: 1 << 40})
	maps := map[string]func() reflect.Value{
		"slots by entry": func() reflect.Value { return reflect.ValueOf(table.few.where) },
		"hash indexes":   func() reflect.Value { return reflect.ValueOf(table.Index) },
	}
	made, room, steps := map[string]uintptr{}, map[string]int{}, map[string]int{}
	look := func(prune bool) {
		for name, m := range maps {
			v := m()
			if v.Pointer() != made[name] {
				made[name], room[name] = v.Pointer(), 0
			}
			room[name] = max(room[name], v.Len())
			if prune {
				steps[name] += room[name]
			}
		}
	}
	stored := 0
	element := func(n int) {
		for i := range n {
			for rule := range memoScan + 2 { // long enough for an index
				p.MemoPut(MemoKey{Rule: rule, Pos: table.Base + i, Threshold: true}, table.Alloc())
			}
			stored++
		}
		look(true)
		table.Prune(table.Base + max(n, window))
		look(false)
	}
	element(long)
	if len(made) != 2 || made["slots by entry"] == 0 || made["hash indexes"] == 0 || steps["hash indexes"] != long {
		t.Fatalf("the long element takes the maps %v with the steps %v, want both, with an index at each of %d positions", made, steps, long)
	}
	for range prunes {
		element(2)
	}
	for name, n := range steps {
		if limit := 4*stored + window*prunes; n > limit {
			t.Errorf("%s: %d prunes take %d steps for %d positions with entries, want at most %d", name, prunes+1, n, stored, limit)
		}
	}
}

// prunedMemoOf returns a table that holds n positions with a threshold entry, every eighth one, and a hash index at
// each of them.
func prunedMemoOf(n int) *MemoTable {
	table := NewMemoTable()
	table.Index = make(map[int]memoIndex[MemoEntry])
	for i := range n {
		e := &MemoEntry{}
		*table.needThreshold(8*i, 0) = e
		ix := memoIndex[MemoEntry]{1: e}
		table.Index[8*i] = ix
		table.IndexBytes += indexBytes(ix)
	}
	return table
}

// TestMemoPruneSurvivors checks that the prunes take no longer for the entries that stay: with 256 times as many
// positions ahead of them they may take 32 times as long, which leaves room for the caches. A walk over what stays
// takes hundreds of times as long.
func TestMemoPruneSurvivors(t *testing.T) {
	const window, prunes, small = 1024, 16, 1 << 12
	least := func(n int) time.Duration {
		best := time.Duration(math.MaxInt64)
		for range 3 {
			table := prunedMemoOf(n)
			goruntime.GC() // none in the middle of the prunes
			start := time.Now()
			for i := range prunes {
				table.Prune((i + 1) * window)
			}
			best = min(best, time.Since(start))
			if want := n - prunes*window/8; len(table.few.heads) != want || len(table.Index) != want {
				t.Fatalf("%d slots and %d indexes stay, want %d", len(table.few.heads), len(table.Index), want)
			}
		}
		return best
	}
	if few, many := least(small), least(256*small); many > 32*few {
		t.Errorf("%d prunes take %v with %d positions ahead and %v with %d", prunes, few, small, many, 256*small)
	}
}

// TestMemoPruneKeepsIndexes checks that the indexes of the positions that stay outlive the map that holds them: a
// prune goes on with a new one when the indexes before are gone, and counts the bytes of those that it holds.
func TestMemoPruneKeepsIndexes(t *testing.T) {
	const n, stay = 5000, 10
	table := prunedMemoOf(n)
	made := reflect.ValueOf(table.Index).Pointer()
	for i, floor := range []int{8 * (n - stay), 8*(n-stay) + 8} {
		table.Prune(floor)
		var bytes uint64
		for j := range stay - i {
			e := *table.at(8 * j)
			ix := table.Index[floor+8*j]
			if len(ix) != 1 || ix[1] != e {
				t.Fatalf("prune %d: the index of the position %d is %v, want that of its entry %p", i, floor+8*j, ix, e)
			}
			bytes += indexBytes(ix)
		}
		if len(table.Index) != stay-i || table.IndexBytes != bytes {
			t.Fatalf("prune %d: %d indexes, counted as %d bytes, want %d of %d", i, len(table.Index), table.IndexBytes, stay-i, bytes)
		}
	}
	if reflect.ValueOf(table.Index).Pointer() == made {
		t.Fatalf("a map that held %d indexes stays for %d", n, stay)
	}
}
