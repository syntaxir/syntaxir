package libgo

import (
	"reflect"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// TestStreamStrictEntriesGoWithTheCommits checks what the recovery pass of a stream holds of the
// strict memo: the strict pass hands it no entry before the commit point that it resumes at, and a
// commit that prunes its memo prunes the strict entries before the commit point too, returns the
// memory of their slots and still finds the later ones, through the index of a long chain as well
// (spec/runtime/streaming.md#memory).
func TestStreamStrictEntriesGoWithTheCommits(t *testing.T) {
	const floor, commit = 100, 130 // the last prune of the strict pass and its last commit point
	rules := []*Rule{{Id: 0, Name: "item", strictId: -1}, {Id: 1, Name: "word", strictId: 0, adoptable: true}}
	rec := &Rule{g: &grammar{rules: rules}}
	p := &Parser{g: &grammar{}, Stream: &streamInput{memoBase: floor}}
	p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
	put := func(rule, pos, min int) {
		e := p.memo.alloc()
		e.reset(memoSide{ok: true, end: int32(pos + 1)})
		p.memo.put(rule, pos-floor, min, nil, e, nil, 1<<20)
	}
	long := []int{1700, 1701}
	for _, pos := range []int{110, 129, 130, 140, 1500} {
		put(0, pos, 0)
		put(1, pos, 0) // no entry of an adoptable rule
	}
	for _, pos := range long {
		for min := range 2 * memoScan {
			put(0, pos, min)
		}
	}
	p.ckpt = checkpoints{ck: &streamCheckpoint{pos: commit, count: 3}, mode: checkpointRecord}
	q := &Parser{g: rec.g, Stream: &streamInput{memoBase: commit}}
	q.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
	p.handStrictEntries(q, rec, parseOptions{})

	held := func() []int {
		var at []int
		for i, e := range q.strictMemo.slots {
			if e != nil {
				at = append(at, q.strictBase+i)
			}
		}
		return at
	}
	if want := []int{130, 140, 1500, 1700, 1701}; !reflect.DeepEqual(held(), want) {
		t.Fatalf("the recovery pass gets strict entries at %v, want %v", held(), want)
	}
	finds := func(pos, min int) bool {
		e := q.strictAnswer(rules[1], pos, min, nil)
		return e != nil && int(e.end) == pos+1 && int(e.min) == min
	}
	check := func(positions ...int) {
		t.Helper()
		if !reflect.DeepEqual(held(), positions) {
			t.Errorf("the recovery pass holds strict entries at %v, want %v", held(), positions)
		}
		for _, pos := range []int{110, 130, 140, 1500, 1700, 1701} {
			want := false
			for _, at := range positions {
				want = want || at == pos
			}
			if finds(pos, 0) != want {
				t.Errorf("the lookup at %d finds an entry: %v, want %v", pos, !want, want)
			}
		}
	}
	check(130, 140, 1500, 1700, 1701)
	for _, pos := range long {
		for min := range 2 * memoScan {
			if !finds(pos, min) {
				t.Fatalf("no strict entry at %d for the level %d", pos, min)
			}
		}
	}
	if len(q.strictMemo.index) != len(long) {
		t.Fatalf("%d indexes of long chains, want %d", len(q.strictMemo.index), len(long))
	}
	before, index := q.strictMemo.memBytes, q.strictMemo.indexBytes
	q.pruneStreamMemo(1701)
	check(1701)
	if got, want := before-q.strictMemo.memBytes, uint64(1701-commit)*ptrBytes; got != want {
		t.Errorf("the prune returns %d bytes of slots, want %d", got, want)
	}
	if q.strictMemo.indexBytes*2 != index || !finds(1701, 2*memoScan-1) {
		t.Errorf("after the prune the indexes take %d of %d bytes, the last level is found: %v", q.strictMemo.indexBytes, index, finds(1701, 2*memoScan-1))
	}
	q.pruneStreamMemo(5000)
	check()
}
