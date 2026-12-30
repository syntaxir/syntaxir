package libgo

import (
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestMemoPutReleasesReplacedEntry checks that a store which replaces the entry of the same key
// leaves the replaced entry holding no result, on the four memo paths (the table of Nodes, with and
// without budget controls, and the typed memo, likewise) and on both ways of finding the entry: the
// walk of a short chain and the index of a long one. A Document replaces entries on every parse
// after an edit; an entry that kept its result would keep the values of that parse, and the slabs
// they were allocated from, alive for the life of the Document. The table of Nodes also returns
// the entry to its free list, as the engine's table does (state.MemoTable.put).
func TestMemoPutReleasesReplacedEntry(t *testing.T) {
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
						func(i int, e memoHit[any]) memoHit[any] { return tp.memoPut(rule, pos, 0, envOf(i), false, e) },
						func(i int) memoHit[any] { return tp.memoGet(rule, pos, 0, envOf(i), false) })
					return
				}
				replaceEntry(t, &p.memo.memoTable, new(valueimpl.Node), new(valueimpl.Node), pos, chain.keys, chain.key,
					func(i int, e memoHit[*valueimpl.Node]) memoHit[*valueimpl.Node] {
						return p.memoPut(rule, pos, 0, envOf(i), false, e)
					},
					func(i int) memoHit[*valueimpl.Node] { return p.memoGet(rule, pos, 0, envOf(i), false) })
			})
		}
	}
}

// replaceEntry stores an entry with the value before under each of keys keys, stores one with the value
// after under the key at, and checks what the store left of the entry that it replaced.
func replaceEntry[V comparable](t *testing.T, m *memoTable[V], before, after V, pos, keys, at int, put func(i int, e memoHit[V]) memoHit[V], get func(i int) memoHit[V]) {
	var old memoHit[V]
	for i := range keys {
		e := put(i, m.newEntry(pos, before, true, pos+1, false, 0))
		if i == at {
			old = e
		}
	}
	value := m.vals.at(old.valRef())
	fresh := m.newEntry(pos, after, true, pos+2, false, 0)
	if got := put(at, fresh); got != fresh {
		t.Fatalf("store returned %+v, want the new entry %+v", got, fresh)
	}
	if got := get(at); got.c != fresh.c || got.value() != after || got.end() != pos+2 {
		t.Fatalf("lookup found %+v, want the new entry %+v", got, fresh)
	}
	if *value != *new(V) || old.ok() {
		t.Fatalf("the replaced entry still holds its result: value %v, ok %v", *value, old.ok())
	}
	if live, retired := m.counts(); live != keys || retired != 1 {
		t.Fatalf("%d entries and %d retired ones, want %d and 1", live, retired, keys)
	}
	// The next entry with a value takes the cell and the place of the value.
	if next := m.newEntry(pos, before, true, pos, false, 0); next.c != old.c || m.vals.at(next.valRef()) != value {
		t.Fatal("the store after a replacement does not reuse the retired entry")
	}
}
