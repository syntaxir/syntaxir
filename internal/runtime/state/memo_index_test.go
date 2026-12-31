//go:build !sxir_budget_controls_reference

package state

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestMemoIndexMatchesChain drives random lookups and stores of both table
// paths against a plain map and checks that the chain holds the same entries.
// The keys cluster on few positions, so the chains pass memoScan and the index
// is built, extended and used for replacement.
func TestMemoIndexMatchesChain(t *testing.T) {
	envs := [][]any{nil, {1}, {int64(1)}, {"a"}, {"ab"}, {true}, {false}, {0.0}, {1.5}, {nil}, {[2]int{1, 2}}, {&struct{}{}}}
	for i := 0; i < 40; i++ {
		envs = append(envs, []any{i, fmt.Sprint("s", i%7)})
	}
	for _, budgeted := range []bool{false, true} {
		t.Run(fmt.Sprint("budgeted=", budgeted), func(t *testing.T) {
			rng := rand.New(rand.NewSource(1))
			table := NewMemoTable()
			p := memoStorageParser(table, runtime.Limits{Compute: 1 << 40})
			if !budgeted {
				p.Control = nil
			}
			get := func(k MemoKey) memoHit[*valueimpl.Node] {
				if budgeted {
					return p.memoGet(k)
				}
				key := k.key()
				return table.get(k.Pos, &key, 0)
			}
			put := func(k MemoKey) {
				d := draftAt[*valueimpl.Node](k.Pos, nil, true, k.Pos, false)
				if budgeted {
					p.memoStore(k, d)
				} else {
					storeDraft(&table.memoTable, d, k.key(), 0, 0)
				}
			}
			type key struct {
				rule, pos, min int
				silent         bool
				env            string
			}
			want := map[key]*memoCell{}
			keys := map[key]MemoKey{}
			for step := 0; step < 20000; step++ {
				env := envs[rng.Intn(len(envs))]
				k := MemoKey{Rule: rng.Intn(4), Pos: rng.Intn(5), Min: rng.Intn(2), MissingSilent: rng.Intn(4) == 0, Env: env}
				wk := key{k.Rule, k.Pos, k.Min, k.MissingSilent, envKey(env)}
				if env != nil {
					if _, ok := env[0].(*struct{}); ok {
						wk.env = fmt.Sprintf("%p", env[0])
					}
				}
				got := get(k)
				if w := want[wk]; got.c != w {
					t.Fatalf("step %d: get %+v = %p want %p", step, k, got.c, w)
				}
				if rng.Intn(3) == 0 {
					continue
				}
				put(k)
				want[wk], keys[wk] = get(k).c, k
			}
			n := 0
			table.Each(func(MemoStored) { n++ })
			if n != len(want) {
				t.Fatalf("chains hold %d entries, want %d", n, len(want))
			}
			if len(table.index) == 0 {
				t.Fatal("no position was indexed")
			}
			// Dropping positions drops their indexes; lookups still agree.
			table.Prune(3)
			if len(table.index) == 0 || len(table.index) > 2 {
				t.Fatalf("%d positions indexed of the two kept", len(table.index))
			}
			for wk, k := range keys {
				if k.Pos < 3 {
					continue
				}
				if got := get(k); got.c != want[wk] {
					t.Fatalf("after the prune: get %+v = %p want %p", k, got.c, want[wk])
				}
			}
			for pos, ix := range table.index {
				n := 0
				for c := table.cellOf(*table.slot(pos - table.Floor())); c != nil; c = table.cellOf(c.key) {
					n++
				}
				if len(ix) != n {
					t.Fatalf("the index of position %d holds %d entries, its chain %d", pos, len(ix), n)
				}
			}
			documentMemo(&table.memoTable)
			table.Splice([]DocEdit{{Start: 3, End: 4, Delta: 2}})
			if table.index != nil {
				t.Fatal("indexes kept across a splice")
			}
		})
	}
}

// TestMemoIndexLookupCost checks the budget of a lookup in a long chain: it
// does not grow with the number of entries at the position.
func TestMemoIndexLookupCost(t *testing.T) {
	cost := func(entries int) uint64 {
		table := NewMemoTable()
		p := memoStorageParser(table, runtime.Limits{Compute: 1 << 40})
		for i := 0; i < entries; i++ {
			p.MemoPut(MemoKey{Rule: 1, Pos: 0, Env: []any{i}}, MemoStored{})
		}
		p.MemoGet(MemoKey{Rule: 1, Pos: 0, Env: []any{-1}}) // builds the index
		before := p.Control.Used
		for i := 0; i < 50; i++ {
			p.MemoGet(MemoKey{Rule: 1, Pos: 0, Env: []any{0}})
		}
		return p.Control.Used - before
	}
	small, large := cost(100), cost(5000)
	if small != large {
		t.Fatalf("lookup cost depends on the chain: %d steps with 100 entries, %d with 5000", small, large)
	}
}

func envKey(env []any) string {
	s := ""
	for _, v := range env {
		s += fmt.Sprintf("%T:%v|", v, v)
	}
	return s
}

// TestMemoIndexBudgetedPrune checks that the budgeted prune of a stream drops the indexes of the
// positions it discards, as the ordinary prune does, and keeps the others usable.
func TestMemoIndexBudgetedPrune(t *testing.T) {
	for _, budgeted := range []bool{false, true} {
		table := NewMemoTable()
		p := memoStorageParser(table, runtime.Limits{Compute: 1 << 40})
		if !budgeted {
			p.Control = nil
		}
		for pos := 0; pos < 2000; pos++ {
			for i := 0; i < 40; i++ {
				table.Store(MemoStored{Key: MemoKey{Rule: 1, Pos: pos, Env: []any{i}}})
			}
			p.MemoGet(MemoKey{Rule: 1, Pos: pos, Env: []any{-1}}) // builds the index
		}
		if len(table.index) != 2000 {
			t.Fatalf("budgeted=%v: %d indexes before the prune, want 2000", budgeted, len(table.index))
		}
		p.PruneStreamMemo(1990)
		if len(table.index) != 10 {
			t.Fatalf("budgeted=%v: %d indexes after the prune, want 10", budgeted, len(table.index))
		}
		if _, ok := table.Load(MemoKey{Rule: 1, Pos: 1995, Env: []any{7}}); !ok {
			t.Fatalf("budgeted=%v: entry at a kept position lost", budgeted)
		}
	}
}

// TestMemoIndexStreamCommit checks that the commits of a controlled stream keep the number of
// retained indexes bounded by the positions not yet pruned.
func TestMemoIndexStreamCommit(t *testing.T) {
	c := NewBudgetControl(nil, runtime.Limits{Compute: 1 << 40})
	p := NewControlledStreamParser(&SharedProgram{}, strings.NewReader(strings.Repeat("a", 6000)), input.CodePoints, c)
	for pos := 0; pos < 5000; pos++ {
		for i := 0; i < 40; i++ {
			p.MemoPut(MemoKey{Rule: 1, Pos: pos, Env: []any{i}}, MemoStored{})
		}
		p.MemoGet(MemoKey{Rule: 1, Pos: pos, Env: []any{-1}}) // builds the index
		if pos%100 == 99 {
			p.Pos = pos
			p.Fill(pos + 1)
			p.Commit(pos)
		}
	}
	if n := len(p.Memo.index); n > 1100 {
		t.Fatalf("a committed stream retains %d indexes of 5000 positions", n)
	}
}
