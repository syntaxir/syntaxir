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
