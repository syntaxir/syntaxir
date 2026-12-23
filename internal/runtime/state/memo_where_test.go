//go:build !sxir_budget_controls_reference

package state

import (
	"fmt"
	"math/rand"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
)

// TestMemoKeptByEntry checks the two forms of the slots of the engine's memo against a model of its
// entries, on the path of a parse with controls and on that of one without. A table whose stores are
// all at marked starts holds one slot for each position with an entry and counts a slot and a map
// entry for each, as the library of generated Go parsers does; a prune drops those before the new
// base; and the first store at a position that is not marked gives every position its slot and counts
// the slots alone.
func TestMemoKeptByEntry(t *testing.T) {
	for _, budgeted := range []bool{false, true} {
		t.Run(fmt.Sprint("budgeted=", budgeted), func(t *testing.T) {
			rng := rand.New(rand.NewSource(1))
			table := NewMemoTable()
			p := memoStorageParser(table, runtime.Limits{Compute: 1 << 40})
			if !budgeted {
				p.Control = nil
			}
			model := map[[2]int]*MemoEntry{}
			positions := map[int]bool{}
			put := func(rule, pos int) {
				t.Helper()
				e := table.Alloc()
				if kept := p.MemoPut(MemoKey{Rule: rule, Pos: pos}, e); kept != e {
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
						put(rule, pos)
					}
				}
				check(fmt.Sprint("round ", round))
				if !table.byEntry || len(table.Slots) != len(positions) {
					t.Fatalf("round %d: %d slots for %d positions (by entry: %t)", round, len(table.Slots), len(positions), table.byEntry)
				}
				if want := uint64(len(positions)) * (memoSlotBytes + whereBytes); table.MemBytes != want {
					t.Fatalf("round %d: the table counts %d bytes for its slots, want %d", round, table.MemBytes, want)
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
				if want := uint64(len(positions)) * (memoSlotBytes + whereBytes); table.MemBytes != want {
					t.Fatalf("round %d: after the prune the table counts %d bytes for its slots, want %d", round, table.MemBytes, want)
				}
			}
			// The first store at a position without a mark makes the table dense.
			top := 0
			for pos := range positions {
				top = max(top, pos)
			}
			put(0, top+10)
			if table.byEntry || len(table.Slots) != top+10-floor+1 {
				t.Fatalf("a store without a mark left %d slots (by entry: %t), want %d", len(table.Slots), table.byEntry, top+10-floor+1)
			}
			if want := uint64(len(table.Slots)) * memoSlotBytes; table.MemBytes != want {
				t.Fatalf("the dense table counts %d bytes for its slots, want %d", table.MemBytes, want)
			}
			check("dense")
		})
	}
}
