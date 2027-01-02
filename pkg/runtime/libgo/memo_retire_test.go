package libgo

import (
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestMemoStoreReleasesReplacedEntry checks that a store which replaces the entry of the same key leaves
// nothing that holds the replaced result, on the four memo paths (the table of Nodes, with and
// without budget controls, and the typed memo, likewise) and on both ways of finding the entry: the
// walk of a short chain and the index of a long one. A Document replaces entries on every parse
// after an edit; an entry that kept its result would keep the values of that parse, and the slabs
// they were allocated from, alive for the life of the Document. A result with a value takes the cell of
// the entry and the place of its value; one without a value takes a cell of its own, and the entry goes
// to the free list for the next result with a value.
func TestMemoStoreReleasesReplacedEntry(t *testing.T) {
	const pos, rule = 3, 1
	// Keys 0..n-1 at one position; the long chain passes memoScan, so its later keys are found
	// through the index.
	for _, chain := range []struct {
		name string
		keys int
		key  int
	}{{"short chain", 1, 0}, {"long chain", 2 * memoScan, memoScan + 5}} {
		envOf := func(i int) []any { return []any{i} }
		type kind struct {
			name            string
			budgeted, typed bool
		}
		for _, k := range []kind{{"nodes", false, false}, {"nodes budgeted", true, false}, {"typed", false, true}, {"typed budgeted", true, true}} {
			t.Run(chain.name+"/"+k.name, func(t *testing.T) {
				p := &Parser{}
				if k.budgeted {
					p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
				}
				tp := &TParser{Parser: p}
				if k.typed {
					replaceEntry(t, &tp.tmemo, any("old"), any("new"), pos, chain.keys, chain.key,
						func(i int, d *memoDraft[any]) { tp.memoStore(rule, 0, envOf(i), false, d) },
						func(i int) memoHit[any] { return tp.memoGet(rule, pos, 0, envOf(i), false) })
					return
				}
				replaceEntry(t, &p.memo.memoTable, new(valueimpl.Node), new(valueimpl.Node), pos, chain.keys, chain.key,
					func(i int, d *memoDraft[*valueimpl.Node]) { p.memoStore(rule, 0, envOf(i), false, d) },
					func(i int) memoHit[*valueimpl.Node] { return p.memoGet(rule, pos, 0, envOf(i), false) })
			})
		}
	}
}

// replaceEntry stores an entry with the value before under each of keys keys, replaces the one under the key
// at by a result with the value after and then by one without a value, and checks what each store left of
// the entry that it replaced.
func replaceEntry[V comparable](t *testing.T, m *memoTable[V], before, after V, pos, keys, at int, put func(i int, d *memoDraft[V]), get func(i int) memoHit[V]) {
	for i := range keys {
		put(i, draftAt(pos, before, true, pos+1, false))
	}
	old := get(at)
	place := func(e memoHit[V]) *V { return &m.cells.vals[e.r>>memoBlockLog][e.r&(memoBlockLen-1)] }
	value := place(old)
	check := func(retired int, v V, end int) memoHit[V] {
		got := get(at)
		if !got.found() || got.value() != v || got.end() != end {
			t.Fatalf("lookup found %+v, want the entry with the value %v that ends at %d", got, v, end)
		}
		if live, free := m.counts(); live != keys || free != retired {
			t.Fatalf("%d entries and %d retired ones, want %d and %d", live, free, keys, retired)
		}
		return got
	}
	put(at, draftAt(pos, after, true, pos+2, false))
	if got := check(0, after, pos+2); got.c != old.c || *value != after {
		t.Fatalf("the replaced result still holds its place: value %v", *value)
	}
	put(at, draftAt(pos, *new(V), true, pos+3, false))
	if got := check(1, *new(V), pos+3); got.c == old.c || *value != *new(V) || old.ok() {
		t.Fatalf("the replaced entry still holds its result: value %v, ok %v", *value, old.ok())
	}
	// The next result with a value takes the retired cell and the place of the value.
	put(keys, draftAt(pos, before, true, pos, false))
	if next := get(keys); next.c != old.c || place(next) != value {
		t.Fatal("the store after a replacement does not reuse the retired entry")
	}
}
