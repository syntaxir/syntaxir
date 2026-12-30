package libgo

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestMemoIndexMatchesChain drives random lookups and stores of the three memo
// paths (the table of Nodes, with and without budget controls, and the typed
// memo, likewise) against a plain map. The keys cluster on few positions, so
// the chains pass memoScan and the index is built, extended and used for
// replacement.
func TestMemoIndexMatchesChain(t *testing.T) {
	envs := [][]any{nil, {1}, {int64(1)}, {"a"}, {"ab"}, {true}, {false}, {0.0}, {1.5}, {nil}, {[2]int{1, 2}}, {&struct{}{}}}
	for i := 0; i < 40; i++ {
		envs = append(envs, []any{i, fmt.Sprint("s", i%7)})
	}
	envKey := func(env []any) string {
		s := ""
		for _, v := range env {
			if _, ok := v.(*struct{}); ok {
				s += fmt.Sprintf("%p|", v)
			} else {
				s += fmt.Sprintf("%T:%v|", v, v)
			}
		}
		return s
	}
	type kind struct {
		name     string
		budgeted bool
		typed    bool
	}
	for _, k := range []kind{{"nodes", false, false}, {"nodes budgeted", true, false}, {"typed", false, true}, {"typed budgeted", true, true}} {
		t.Run(k.name, func(t *testing.T) {
			rng := rand.New(rand.NewSource(1))
			p := &Parser{}
			if k.budgeted {
				p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
			}
			tp := &TParser{Parser: p}
			type key struct {
				rule, pos, min int
				env            string
			}
			want := map[key]*memoCell{}
			for step := 0; step < 20000; step++ {
				env := envs[rng.Intn(len(envs))]
				rule, pos, min := rng.Intn(4), rng.Intn(5), rng.Intn(2)
				wk := key{rule, pos, min, envKey(env)}
				var got *memoCell
				if k.typed {
					got = tp.memoGet(rule, pos, min, env, false).c
				} else {
					got = p.memoGet(rule, pos, min, env, false).c
				}
				if got != want[wk] {
					t.Fatalf("step %d: get %+v = %p, want %p", step, wk, got, want[wk])
				}
				if rng.Intn(3) == 0 {
					continue
				}
				if k.typed {
					tp.memoStore(rule, min, env, false, draftAt[any](pos, nil, true, pos, false))
					want[wk] = tp.memoGet(rule, pos, min, env, false).c
				} else {
					p.memoStore(rule, min, env, false, draftAt[*valueimpl.Node](pos, nil, true, pos, false))
					want[wk] = p.memoGet(rule, pos, min, env, false).c
				}
			}
			n, _ := p.memo.counts()
			indexes := len(p.memo.index)
			if k.typed {
				n, _ = tp.tmemo.counts()
				indexes = len(tp.tmemo.index)
			}
			if indexes == 0 {
				t.Fatal("no position was indexed")
			}
			if n != len(want) {
				t.Fatalf("chains hold %d entries, want %d", n, len(want))
			}
		})
	}
}

// TestMemoIndexStreamPrune checks that pruning a stream's memo keeps the
// indexes of the positions that remain, at their new offsets.
func TestMemoIndexStreamPrune(t *testing.T) {
	p := &Parser{Stream: &streamInput{}}
	for pos := 0; pos < 6; pos++ {
		for i := 0; i < 40; i++ {
			storeDraft(&p.memo.memoTable, draftAt[*valueimpl.Node](pos, nil, true, pos, false), memoKey{rule: 1, env: []any{i}}, 0, 0)
		}
		p.memo.get(pos, &memoKey{rule: 1, env: []any{-1}}, 0) // builds the index
	}
	p.pruneStreamMemo(3)
	if len(p.memo.index) != 3 {
		t.Fatalf("%d indexes after the prune, want 3", len(p.memo.index))
	}
	for pos := 3; pos < 6; pos++ {
		for i := 0; i < 40; i++ {
			if !p.memo.get(pos, &memoKey{rule: 1, env: []any{i}}, 0).found() {
				t.Fatalf("entry %d at position %d lost by the prune", i, pos)
			}
		}
	}
}

// TestDocOnlyLookupComparesAssignments checks the lookup of a rule that only a Document parse memoizes:
// a key whose string the same assignment bound is a hit, in other memory too, and one that another
// assignment bound is a miss, with the same bytes too; initial values, which no assignment bound, are
// compared as values. The lookup of any other rule finds the equal string.
func TestDocOnlyLookupComparesAssignments(t *testing.T) {
	big := strings.Repeat("x", 1<<16)
	clone := strings.Clone(big)
	p := &Parser{}
	p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
	// put stores a result of the rule under the key at 0 and returns the entry that a lookup finds.
	put := func(p *Parser, rule int, key []any, ident bool) memoHit[*valueimpl.Node] {
		p.memoStore(rule, 0, key, ident, draftAt[*valueimpl.Node](0, nil, true, 0, false))
		return p.memoGet(rule, 0, 0, key, ident)
	}
	e := put(p, 1, []any{assigned{s: big, stamp: 1}}, true)
	if got := p.memoGet(1, 0, 0, []any{assigned{s: clone, stamp: 1}}, true); !e.found() || got != e {
		t.Errorf("the same assignment: entry %v, want the entry", got == e)
	}
	if got := p.memoGet(1, 0, 0, []any{assigned{s: big, stamp: 2}}, true); got.found() {
		t.Errorf("another assignment of the same bytes: found %v, want a miss", got.found())
	}
	if got := p.memoGet(1, 0, 0, []any{big}, true); got.found() {
		t.Errorf("the initial value against an assignment: found %v, want a miss", got.found())
	}
	initial := put(p, 2, []any{big}, true)
	if got := p.memoGet(2, 0, 0, []any{clone}, true); !initial.found() || got != initial {
		t.Errorf("equal initial values: entry %v, want the entry", got == initial)
	}
	// The lookup of any other rule finds the key, for a string of any length as for a value that is
	// not a string.
	for _, key := range []any{int64(7), "x", big} {
		q := &Parser{}
		q.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
		x := put(q, 1, []any{key}, false)
		if got := q.memoGet(1, 0, 0, []any{key}, false); !x.found() || got != x {
			t.Errorf("key %T: entry %v, want the entry", key, got == x)
		}
	}
	other := put(p, 3, []any{big}, false)
	if got := p.memoGet(3, 0, 0, []any{clone}, false); !other.found() || got != other {
		t.Errorf("a rule a fresh parse memoizes: found %v, want the entry", got == other)
	}
}
