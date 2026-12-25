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
					var old *tmemoEntry
					for i := 0; i < chain.keys; i++ {
						e := &tmemoEntry{val: "old", ok: true, end: pos + 1}
						tp.memoPut(rule, pos, 0, envOf(i), false, e)
						if i == chain.key {
							old = e
						}
					}
					fresh := &tmemoEntry{val: "new", ok: true, end: pos + 2}
					if got := tp.memoPut(rule, pos, 0, envOf(chain.key), false, fresh); got != fresh {
						t.Fatalf("store returned %p, want the new entry %p", got, fresh)
					}
					if got := tp.memoGet(rule, pos, 0, envOf(chain.key), false); got != fresh {
						t.Fatalf("lookup found %p, want the new entry %p", got, fresh)
					}
					if old.val != nil || old.ok {
						t.Fatalf("the replaced entry still holds its result: %+v", *old)
					}
					return
				}
				table := &p.memo
				var old *memoEntry
				for i := 0; i < chain.keys; i++ {
					e := table.alloc()
					e.node, e.ok, e.end = new(valueimpl.Node), true, pos+1
					table.putAny(p, rule, pos, 0, envOf(i), e)
					if i == chain.key {
						old = e
					}
				}
				fresh := table.alloc()
				fresh.node, fresh.ok, fresh.end = new(valueimpl.Node), true, pos+2
				table.putAny(p, rule, pos, 0, envOf(chain.key), fresh)
				if got := table.getAny(p, rule, pos, 0, envOf(chain.key)); got != fresh {
					t.Fatalf("lookup found %p, want the new entry %p", got, fresh)
				}
				if old.node != nil || old.ok {
					t.Fatalf("the replaced entry still holds its result: node %p, ok %v", old.node, old.ok)
				}
				if table.free != old {
					t.Fatalf("the replaced entry is not on the free list")
				}
				// A store of the entry that is already stored keeps it.
				table.putAny(p, rule, pos, 0, envOf(chain.key), fresh)
				if got := table.getAny(p, rule, pos, 0, envOf(chain.key)); got != fresh || fresh.node == nil {
					t.Fatalf("storing the stored entry again lost it")
				}
				if table.free != old {
					t.Fatalf("storing the stored entry again retired it")
				}
			})
		}
	}
}

// TestMemoPutRetiresTheEntryItDoesNotKeep checks that a store whose join keeps the entry stored under
// the key, as that of a silent result over one evaluated outside a lookahead does (joinStored), gives
// the new entry back to the free list, with and without budget controls, as the engine's table does,
// and that the typed memo clears it.
// A stream that made such a store on every element held one more charged entry per element.
func TestMemoPutRetiresTheEntryItDoesNotKeep(t *testing.T) {
	const pos, rule = 3, 1
	for _, budgeted := range []bool{false, true} {
		p := &Parser{}
		if budgeted {
			p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
		}
		table := &p.memo
		x := table.alloc()
		x.node, x.ok, x.end = new(valueimpl.Node), true, pos+1
		if got := p.memoPut(rule, pos, 0, nil, false, x); got != x {
			t.Fatalf("budgeted=%v: the first store kept %p, not the stored entry", budgeted, got)
		}
		e := table.alloc()
		e.node, e.ok, e.end, e.silent = new(valueimpl.Node), true, pos+1, true
		if got := p.memoPut(rule, pos, 0, nil, false, e); got != x {
			t.Fatalf("budgeted=%v: the silent store kept %p, not the entry stored before", budgeted, got)
		}
		if table.free != e || e.node != nil {
			t.Fatalf("budgeted=%v: the entry the store did not keep is not back on the free list", budgeted)
		}
		// A typed entry is not reused, but the one the store does not keep holds no value.
		tp := &TParser{Parser: p}
		tx := &tmemoEntry{val: "old", ok: true, end: pos + 1}
		tp.memoPut(rule, pos, 0, nil, false, tx)
		te := &tmemoEntry{val: "new", ok: true, end: pos + 1, silent: true}
		if got := tp.memoPut(rule, pos, 0, nil, false, te); got != tx {
			t.Fatalf("budgeted=%v: the silent typed store kept %p, not the entry stored before", budgeted, got)
		}
		if te.val != nil || te.ok {
			t.Errorf("budgeted=%v: the typed entry the store did not keep still holds its result", budgeted)
		}
		// The same on a chain longer than a lookup walks, whose later keys the index finds.
		const at = pos + 1
		var kept *tmemoEntry
		for i := 0; i < 2*memoScan; i++ {
			e := &tmemoEntry{val: "old", ok: true, end: at + 1}
			tp.memoPut(rule, at, 0, []any{i}, false, e)
			if i == memoScan+5 {
				kept = e
			}
		}
		te = &tmemoEntry{val: "new", ok: true, end: at + 1, silent: true}
		if got := tp.memoPut(rule, at, 0, []any{memoScan + 5}, false, te); got != kept {
			t.Fatalf("budgeted=%v: the silent typed store on a long chain kept %p, not the entry stored before", budgeted, got)
		}
		if te.val != nil || te.ok {
			t.Errorf("budgeted=%v: the typed entry a store on a long chain did not keep still holds its result", budgeted)
		}
	}
}

// TestMemoPutBelowTheStreamFloorRetiresTheEntry checks that a store at a position that a stream prune
// has passed keeps no entry: it gives the new entry back to the free list and returns one that no key
// holds and that carries the result (memo.store), so that what the caller writes in it does not reach
// the retired entry.
func TestMemoPutBelowTheStreamFloorRetiresTheEntry(t *testing.T) {
	for _, budgeted := range []bool{false, true} {
		p := &Parser{Stream: &streamInput{memoBase: 10}}
		if budgeted {
			p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
		}
		table := &p.memo
		e := table.alloc()
		e.node, e.ok, e.end = new(valueimpl.Node), true, 4
		got := p.memoPut(1, 3, 0, nil, false, e)
		if got == e {
			t.Fatalf("budgeted=%v: a store below the floor returned the entry it stored", budgeted)
		}
		if got.node == nil || !got.ok || got.end != 4 {
			t.Fatalf("budgeted=%v: a store below the floor returned ok %v, end %d, not the result it stored", budgeted, got.ok, got.end)
		}
		if table.free != e || e.node != nil {
			t.Fatalf("budgeted=%v: the entry stored below the floor is not back on the free list", budgeted)
		}
		got.far = 9
		if table.free.far != 0 || table.free.next != nil {
			t.Fatalf("budgeted=%v: the writes after the store reached the retired entry", budgeted)
		}
		e2 := table.alloc()
		e2.end = 5
		if again := p.memoPut(1, 3, 0, nil, false, e2); again == got || got.end != 4 || again.end != 5 {
			t.Fatalf("budgeted=%v: a second store below the floor changed the entry the first returned", budgeted)
		}
	}
}

// TestMemoPutBelowTheStreamFloorTakesNoRecords checks that the entry a store below the floor returns
// takes its records from the heap: what the caller writes in it after the store, a present set and
// expectations that need the rare part, adds nothing to the bytes of the table's records, however many
// such stores there are.
func TestMemoPutBelowTheStreamFloorTakesNoRecords(t *testing.T) {
	for _, budgeted := range []bool{false, true} {
		p := &Parser{Stream: &streamInput{memoBase: 10}}
		if budgeted {
			p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
		}
		table := &p.memo
		store := func() {
			e := table.alloc()
			e.ok, e.end = true, 4
			got := p.memoPut(1, 3, 0, nil, false, e)
			got.setPresentSet(&table.sides, got.presentSet()|1<<20)
			got.setExps(&table.sides, []ExpID{1, 2})
		}
		store()
		bytes := table.sides.bytes
		for range 1000 {
			store()
		}
		if got := table.sides.bytes; got != bytes {
			t.Fatalf("budgeted=%v: 1000 stores below the floor took %d bytes of records, %d after one", budgeted, got, bytes)
		}
	}
}
