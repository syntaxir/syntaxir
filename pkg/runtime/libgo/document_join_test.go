package libgo

import (
	"slices"
	"testing"
)

// TestJoinKeptJoinsEntriesOfOneKey checks the join of the entries that an edit brings to one position
// under one key, as the engine's MemoTable.Splice does it: the one computed outside a lookahead stays if
// only one of them is, and otherwise the first kept; it takes the present sets of both, the other is
// retired, and the entries that stay keep their order. Entries of other keys or at other positions are
// not joined.
func TestJoinKeptJoinsEntriesOfOneKey(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name             string
		silent0, silent1 bool
		first            bool // the first kept stays
	}{
		{"the one outside a lookahead stays", true, false, false},
		{"the one outside a lookahead stays, first", false, true, true},
		{"the first stays among equals", false, false, true},
		{"the first stays among silent ones", true, true, true},
	} {
		var tb memoTable
		entry := func(rule int32, silent bool, present uint32) *memoEntry {
			e := tb.alloc()
			e.rule, e.silent = rule, silent
			e.setPresentSet(&tb.sides, present)
			return e
		}
		a, b := entry(1, c.silent0, 1), entry(1, c.silent1, 1<<20)
		other, elsewhere := entry(2, false, 4), entry(1, false, 8)
		var retired []*memoEntry
		stay := []keptAt[*memoEntry]{{a, 5}, {other, 5}, {b, 5}, {elsewhere, 6}}
		got := joinKept(stay, func(e *memoEntry) *memoSide { return &e.memoSide }, &tb.sides, func(e *memoEntry) { retired = append(retired, e) })
		keep, drop := b, a
		if c.first {
			keep, drop = a, b
		}
		want := []keptAt[*memoEntry]{{keep, 5}, {other, 5}, {elsewhere, 6}}
		if !slices.Equal(got, want) || !slices.Equal(retired, []*memoEntry{drop}) {
			t.Fatalf("%s: kept %v, retired %v; want %v and %v", c.name, got, retired, want, drop)
		}
		if p := keep.presentSet(); p != 1|1<<20 || keep.silent != (c.silent0 && c.silent1) {
			t.Fatalf("%s: the entry that stays has present set %b and silent %v", c.name, p, keep.silent)
		}
		if other.presentSet() != 4 || elsewhere.presentSet() != 8 {
			t.Fatalf("%s: the join changed the entries of other keys", c.name)
		}
	}
}
