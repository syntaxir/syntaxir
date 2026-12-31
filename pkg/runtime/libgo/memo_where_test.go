package libgo

import (
	"fmt"
	"math/rand"
	"testing"
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// whereModel is the memo of the test: the entry of each rule at each position.
type whereModel map[[2]int]*memoEntry

// TestMemoKeptByEntry checks the two forms of the slots of the Node memo against a model of its
// entries. A table that holds threshold entries only holds one slot for each position with an entry,
// whatever the positions, and counts a slot and a map entry for each; the first store of a memoized rule
// gives every position its slot, moves the hash indexes of the long chains with them and counts the slots
// alone. It does so also at a start that has a threshold entry and a mark, where a table that stayed kept by
// entry would hide the entry from the lookups of the memoized rule.
func TestMemoKeptByEntry(t *testing.T) {
	for _, pos := range []int{9, 7} {
		t.Run(fmt.Sprintf("memoized rule at %d", pos), func(t *testing.T) { testMemoKeptByEntry(t, pos) })
	}
}

func testMemoKeptByEntry(t *testing.T, memoized int) {
	const n = 1 << 20
	p := &Parser{n: n}
	model := whereModel{}
	put := func(rule, pos int) {
		t.Helper()
		e := p.memo.alloc()
		if kept := p.thrPut(rule, pos, 0, nil, e); kept != e {
			t.Fatalf("the store of rule %d at %d kept another entry", rule, pos)
		}
		model[[2]int{rule, pos}] = e
	}
	check := func(when string) {
		t.Helper()
		for k, e := range model {
			if got := p.thrGet(k[0], k[1], 0, nil); got != e {
				t.Fatalf("%s: the lookup of threshold rule %d at %d returns %p, want %p", when, k[0], k[1], got, e)
			}
			if got := p.memoGet(k[0], k[1], 0, nil, false); got != e && !p.memo.byEntry {
				t.Fatalf("%s: the lookup of memoized rule %d at %d returns %p, want %p", when, k[0], k[1], got, e)
			}
		}
		for _, pos := range []int{0, 1, 4095, n} {
			if _, ok := model[[2]int{0, pos}]; !ok && (p.memoGet(0, pos, 0, nil, false) != nil || p.thrGet(0, pos, 0, nil) != nil) {
				t.Fatalf("%s: the lookup at %d, which holds no entry, returns one", when, pos)
			}
		}
	}

	// Threshold entries at marked starts, far apart, one position with a chain long enough for a hash
	// index (memoScan).
	starts := []int{n - 5, 7, 500_000, 4096}
	for _, pos := range starts {
		p.thrMark(pos)
		put(1, pos)
	}
	for rule := 2; rule < 2+3*memoScan; rule++ {
		put(rule, 4096)
	}
	check("by entry")
	if !p.memo.byEntry || len(p.memo.slots) != len(starts) {
		t.Fatalf("the table holds %d slots (by entry: %t), want the %d of its positions", len(p.memo.slots), p.memo.byEntry, len(starts))
	}
	if want := uint64(len(starts)) * (ptrBytes + whereBytes); p.memo.memBytes != want {
		t.Fatalf("the table counts %d bytes for its slots, want %d", p.memo.memBytes, want)
	}
	if len(p.memo.index) != 1 {
		t.Fatalf("the table has %d hash indexes, want that of the long chain", len(p.memo.index))
	}
	if lines := p.memoLines(); len(lines) != len(model) || lines[0][:len("entry 7:")] != "entry 7:" {
		t.Fatalf("the report lists %d entries from %q, want %d in the order of their positions", len(lines), lines[0], len(model))
	}

	// The entry of another threshold rule keeps the form.
	put(100, 7)
	if !p.memo.byEntry || len(p.memo.slots) != len(starts) {
		t.Fatalf("the entry of another threshold rule changed the form or the slots (%d)", len(p.memo.slots))
	}

	// The first store of a memoized rule makes the table dense.
	putMemoized := func(rule, pos int) {
		t.Helper()
		e := p.memo.alloc()
		if kept := p.memoPut(rule, pos, 0, nil, false, e); kept != e {
			t.Fatalf("the store of memoized rule %d at %d kept another entry", rule, pos)
		}
		model[[2]int{rule, pos}] = e
	}
	putMemoized(101, memoized)
	if p.memo.byEntry || p.memo.where != nil {
		t.Fatal("the store of a memoized rule left the table kept by entry")
	}
	if want := uint64(n-5+1) * ptrBytes; p.memo.memBytes != want || len(p.memo.slots) != n-5+1 {
		t.Fatalf("the dense table counts %d bytes for %d slots, want %d", p.memo.memBytes, len(p.memo.slots), want)
	}
	if _, ok := p.memo.index[4096]; !ok || len(p.memo.index) != 1 {
		t.Fatalf("the hash index did not move to its position: %d indexes", len(p.memo.index))
	}
	check("dense")
	putMemoized(1, n) // and stays dense, growing as before
	check("dense, grown")
	if p.memo.byEntry {
		t.Fatal("a dense table with slots became one kept by entry")
	}
}

// TestMemoKeptByEntryTyped is TestMemoKeptByEntry for the memo of typed parses, with and without a
// memory count.
func TestMemoKeptByEntryTyped(t *testing.T) {
	for _, c := range []struct {
		counted  bool
		memoized int
	}{{false, 9}, {true, 9}, {false, 7}, {true, 7}} {
		counted := c.counted
		const n = 1 << 20
		q := &Parser{n: n}
		if counted {
			q.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
		}
		p := &TParser{Parser: q}
		if counted != p.memoControlled() {
			t.Fatalf("the memo is controlled: %t, want %t", p.memoControlled(), counted)
		}
		model := map[[2]int]*tmemoEntry{}
		put := func(rule, pos int) {
			t.Helper()
			e := &tmemoEntry{}
			if kept := p.thrPut(rule, pos, 0, nil, e); kept != e {
				t.Fatalf("the store of rule %d at %d kept another entry", rule, pos)
			}
			model[[2]int{rule, pos}] = e
		}
		check := func(when string) {
			t.Helper()
			for k, e := range model {
				if got := p.thrGet(k[0], k[1], 0, nil); got != e {
					t.Fatalf("%s: the lookup of threshold rule %d at %d returns %p, want %p", when, k[0], k[1], got, e)
				}
				if got := p.memoGet(k[0], k[1], 0, nil, false); got != e && !p.memoWhere.byEntry {
					t.Fatalf("%s: the lookup of memoized rule %d at %d returns %p, want %p", when, k[0], k[1], got, e)
				}
			}
			if p.memoGet(1, 8, 0, nil, false) != nil || p.thrGet(1, 8, 0, nil) != nil {
				t.Fatalf("%s: the lookup at 8, which holds no entry, returns one", when)
			}
		}
		starts := []int{n - 5, 7, 500_000, 4096}
		for _, pos := range starts {
			p.thrMark(pos)
			put(1, pos)
		}
		for rule := 2; rule < 2+3*memoScan; rule++ {
			put(rule, 4096)
		}
		check("by entry")
		if !p.memoWhere.byEntry || len(p.memoSlots) != len(starts) {
			t.Fatalf("counted %t: the table holds %d slots (by entry: %t), want %d", counted, len(p.memoSlots), p.memoWhere.byEntry, len(starts))
		}
		used := p.memUsed
		if want := uint64(len(starts)) * (ptrBytes + whereBytes); counted && used != want {
			t.Fatalf("the table counts %d bytes for its slots, want %d", used, want)
		}
		e := &tmemoEntry{}
		if kept := p.memoPut(101, c.memoized, 0, nil, false, e); kept != e {
			t.Fatalf("the store of memoized rule 101 at %d kept another entry", c.memoized)
		}
		model[[2]int{101, c.memoized}] = e
		if want := uint64(n-5+1) * ptrBytes; counted && p.memUsed != want {
			t.Fatalf("the dense table counts %d bytes for its slots, want %d", p.memUsed, want)
		}
		if p.memoWhere.byEntry || len(p.memoSlots) != n-5+1 {
			t.Fatalf("counted %t: the store of a memoized rule left %d slots (by entry: %t)", counted, len(p.memoSlots), p.memoWhere.byEntry)
		}
		check("dense")
	}
}

// TestMemoKeptByEntryStreamPrune checks the prune of a stream's memo that is kept by entry against a
// model: the entries before the new floor go with their slots and map entries, the others stay where
// lookups find them, with their hash indexes, and the count follows the slots.
func TestMemoKeptByEntryStreamPrune(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	p := &Parser{Stream: &streamInput{bs: make([]byte, 1<<16)}}
	model := whereModel{}
	positions := map[int]bool{}
	floor := 0
	for round := 0; round < 40; round++ {
		for i := 0; i < 20; i++ {
			pos := floor + rng.Intn(2000)
			p.thrMark(pos)
			rules := 1
			if rng.Intn(8) == 0 {
				rules = 3 * memoScan
			}
			for rule := 0; rule < rules; rule++ {
				e := p.memo.alloc()
				model[[2]int{rule, pos}] = p.thrPut(rule, pos, 0, nil, e)
			}
			p.thrGet(-1, pos, 0, nil) // builds the index of a long chain
			positions[pos] = true
		}
		floor += rng.Intn(1500)
		p.pruneStreamMemo(floor)
		for pos := range positions {
			if pos < floor {
				delete(positions, pos)
			}
		}
		for k, e := range model {
			got := p.thrGet(k[0], k[1], 0, nil)
			if k[1] < floor {
				delete(model, k)
				if got != nil {
					t.Fatalf("round %d: the entry of rule %d at %d, before the floor %d, is still found", round, k[0], k[1], floor)
				}
			} else if got != e {
				t.Fatalf("round %d: the lookup of rule %d at %d returns %p, want %p", round, k[0], k[1], got, e)
			}
		}
		if !p.memo.byEntry || len(p.memo.slots) != len(positions) || len(p.memo.where) != len(positions) {
			t.Fatalf("round %d: %d slots and %d map entries for %d positions (by entry: %t)", round, len(p.memo.slots), len(p.memo.where), len(positions), p.memo.byEntry)
		}
		if want := uint64(len(positions)) * (ptrBytes + whereBytes); p.memo.memBytes != want {
			t.Fatalf("round %d: the table counts %d bytes for its slots, want %d", round, p.memo.memBytes, want)
		}
		var indexed uint64
		for _, ix := range p.memo.index {
			indexed += indexBytes(ix)
		}
		if indexed != p.memo.indexBytes {
			t.Fatalf("round %d: the indexes count %d bytes, want the %d of those kept", round, p.memo.indexBytes, indexed)
		}
	}
}

// tableForm is what TestMemoFormAcrossParses reads of a table: its form, its gap, the number and the
// capacity of its slots, and the bytes that it counts for them, if it counts them.
type tableForm struct {
	*memoWhere
	gap         memoGap
	slots, room int
	bytes       uint64
	counted     bool
}

// formMemo is a memo of the library under TestMemoFormAcrossParses.
type formMemo struct {
	thrPut, memoPut, thrGet, memoGet func(rule, pos int) any
	form                             func() tableForm
	// next ends the parse and begins another one on the storage that it leaves.
	next func()
	// prune, if not nil, makes a position the floor of the memo.
	prune func(floor int)
}

// nodeFormMemo is the memo of a parse to nodes of n offsets.
func nodeFormMemo(n int, limited, stream bool) formMemo {
	p := &Parser{}
	begin := func(memo memoTable) {
		*p = Parser{n: n, memo: memo}
		if stream {
			p.n, p.Stream = 0, &streamInput{bs: make([]byte, n+1)}
		}
		if limited {
			p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
		}
	}
	begin(memoTable{})
	entry := func(e *memoEntry) any {
		if e == nil {
			return nil
		}
		return e
	}
	m := formMemo{
		thrPut:  func(rule, pos int) any { return entry(p.thrPut(rule, pos, 0, nil, p.memo.alloc())) },
		memoPut: func(rule, pos int) any { return entry(p.memoPut(rule, pos, 0, nil, false, p.memo.alloc())) },
		thrGet:  func(rule, pos int) any { return entry(p.thrGet(rule, pos, 0, nil)) },
		memoGet: func(rule, pos int) any { return entry(p.memoGet(rule, pos, 0, nil, false)) },
		form: func() tableForm {
			t := &p.memo
			return tableForm{&t.memoWhere, t.memoGap, len(t.slots), cap(t.slots), t.memBytes, true}
		},
		next: func() { // as Parser.release does
			b := newKeepBudget()
			begin(p.memo.keep(&b))
		},
	}
	if stream {
		m.prune = p.pruneStreamMemo
	}
	return m
}

// typedFormMemo is the memo of a typed parse of n offsets.
func typedFormMemo(n int, limited bool) formMemo {
	p := &TParser{Parser: &Parser{}}
	begin := func() {
		p.n = n
		if limited {
			p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
		}
	}
	begin()
	entry := func(e *tmemoEntry) any {
		if e == nil {
			return nil
		}
		return e
	}
	return formMemo{
		thrPut:  func(rule, pos int) any { return entry(p.thrPut(rule, pos, 0, nil, &tmemoEntry{})) },
		memoPut: func(rule, pos int) any { return entry(p.memoPut(rule, pos, 0, nil, false, &tmemoEntry{})) },
		thrGet:  func(rule, pos int) any { return entry(p.thrGet(rule, pos, 0, nil)) },
		memoGet: func(rule, pos int) any { return entry(p.memoGet(rule, pos, 0, nil, false)) },
		form: func() tableForm {
			return tableForm{&p.memoWhere, p.memoGap, len(p.memoSlots), cap(p.memoSlots), p.memUsed, limited}
		},
		next: func() { p.recycle(); begin() },
	}
}

// TestMemoFormAcrossParses checks what a store by position rests on (pastSlots): a table kept by entry never
// has the slot of a position by its gap inside its slots, and a dense one has an empty gap, after every step
// that changes a table: the stores of both kinds, which grow it and make it dense, the prune of a stream,
// and the end of a parse, whose storage the next parse takes in either form. After each step it compares the
// table with a model of its entries.
func TestMemoFormAcrossParses(t *testing.T) {
	const n = 4096
	for _, c := range []struct {
		name string
		memo formMemo
	}{
		{"nodes", nodeFormMemo(n, false, false)},
		{"nodes under a memory limit", nodeFormMemo(n, true, false)},
		{"nodes of a stream", nodeFormMemo(n, false, true)},
		{"typed", typedFormMemo(n, false)},
		{"typed under a memory limit", typedFormMemo(n, true)},
	} {
		t.Run(c.name, func(t *testing.T) { testMemoFormAcrossParses(t, c.memo, n) })
	}
}

func testMemoFormAcrossParses(t *testing.T, m formMemo, n int) {
	const memoized = 1000 // the number of the first memoized rule; those below are threshold rules
	rng := rand.New(rand.NewSource(1))
	model, last := map[[2]int]any{}, map[[2]int]any{}
	floor := 0
	check := func(step string) {
		t.Helper()
		f := m.form()
		want := uint64(f.slots) * ptrBytes
		if f.byEntry {
			positions := map[int]bool{}
			for k := range model {
				positions[k[1]] = true
			}
			if f.slots != len(positions) || len(f.where) != f.slots {
				t.Fatalf("%s: a table kept by entry has %d slots and %d map entries for %d positions", step, f.slots, len(f.where), len(positions))
			}
			if first := f.gap.slot(0); first < f.slots || f.gap.slot(n) < first {
				t.Fatalf("%s: a table kept by entry with %d slots has the slot %d for position 0 and %d for %d", step, f.slots, first, f.gap.slot(n), n)
			}
			want += uint64(f.slots) * whereBytes
		} else if f.gap != (memoGap{}) || f.where != nil {
			t.Fatalf("%s: a dense table has the gap %+v and %d map entries", step, f.gap, len(f.where))
		}
		if f.counted && f.bytes != want {
			t.Fatalf("%s: the table counts %d bytes for its slots, want %d", step, f.bytes, want)
		}
		for k, e := range model {
			if f.byEntry && k[0] >= memoized {
				t.Fatalf("%s: a table kept by entry holds the entry of memoized rule %d at %d", step, k[0], k[1])
			}
			if got := m.thrGet(k[0], k[1]); got != e {
				t.Fatalf("%s: the threshold lookup of rule %d at %d returns %p, want %p", step, k[0], k[1], got, e)
			}
			if got := m.memoGet(k[0], k[1]); got != e && !f.byEntry {
				t.Fatalf("%s: the lookup of rule %d at %d returns %p, want %p", step, k[0], k[1], got, e)
			}
		}
		for k := range last {
			if _, ok := model[k]; !ok && (m.thrGet(k[0], k[1]) != nil || m.memoGet(k[0], k[1]) != nil) {
				t.Fatalf("%s: a lookup finds the entry of rule %d at %d, which a prune dropped or an earlier parse stored", step, k[0], k[1])
			}
		}
	}

	// A parse stores threshold entries only, memoized entries only, or both, in shares that lead from each form
	// of the storage to each.
	shares := []int{0, 0, 100, 50, 0, 10, 100} // the memoized rules among the stores, in percent
	reused := map[[2]bool]int{}                // the parses by the form that the storage had and the form they reach
	turned := 0
	was := false
	for parse := 0; parse < 60; parse++ {
		share := shares[parse%len(shares)]
		for i := 0; i < 25; i++ {
			pos := floor + rng.Intn(min(n-floor, 1<<(3+rng.Intn(10)))+1)
			rule, chain, put, step := rng.Intn(4), 1, m.thrPut, "store of a threshold rule"
			if rng.Intn(100) < share {
				rule, put, step = rule+memoized, m.memoPut, "store of a memoized rule"
			}
			if rng.Intn(10) == 0 {
				chain = 3 * memoScan // long enough for a hash index
			}
			before := m.form().byEntry
			for ; chain > 0; chain-- {
				e := put(rule, pos)
				if e == nil {
					t.Fatalf("parse %d: the %s %d at %d keeps no entry", parse, step, rule, pos)
				}
				model[[2]int{rule, pos}] = e
				rule++
			}
			if before && !m.form().byEntry {
				turned++
			}
			check(fmt.Sprintf("parse %d, %s at %d", parse, step, pos))
			if m.prune != nil && rng.Intn(8) == 0 && floor < n/2 {
				floor += rng.Intn(400)
				m.prune(floor)
				for k, e := range model {
					if k[1] < floor {
						last[k] = e
						delete(model, k)
					}
				}
				check(fmt.Sprintf("parse %d, prune at %d", parse, floor))
			}
		}
		reached := m.form().byEntry
		if parse > 0 {
			reused[[2]bool{was, reached}]++
		}
		was = reached
		last, model, floor = model, map[[2]int]any{}, 0
		m.next()
		if f := m.form(); f.slots != 0 || f.room == 0 {
			t.Fatalf("parse %d leaves %d slots and room for %d, want none and the room of its array", parse, f.slots, f.room)
		}
		check(fmt.Sprintf("end of parse %d", parse))
	}
	if len(reused) != 4 || turned == 0 {
		t.Fatalf("the parses do not take the storage of each form for each form (%v), or no store makes a table dense (%d)", reused, turned)
	}
}

// TestStartTableSizedOnce checks that the start table of a parse that has its whole input takes its
// words with the first mark and never again, and that the table of a stream grows with its marks.
func TestStartTableSizedOnce(t *testing.T) {
	const n = 100_000
	p := &Parser{n: n}
	p.thrMark(3)
	words := unsafe.SliceData(p.starts.words)
	if len(p.starts.words) != n>>6+1 {
		t.Fatalf("the first mark took %d words, want the %d of the input", len(p.starts.words), n>>6+1)
	}
	for _, pos := range []int{n, n / 2, 0, n - 1} {
		p.thrMark(pos)
		if !p.thrMarked(pos) {
			t.Fatalf("position %d is not marked", pos)
		}
	}
	if unsafe.SliceData(p.starts.words) != words || len(p.starts.words) != n>>6+1 {
		t.Fatal("a later mark took the words of the table again")
	}
	if p.thrMarked(4) || p.thrMarked(n+1) {
		t.Fatal("a position without a mark is marked")
	}

	s := &Parser{Stream: &streamInput{bs: make([]byte, 64)}}
	s.thrMark(3)
	s.Stream.bs = make([]byte, 1<<12)
	s.thrMark(4000)
	if !s.thrMarked(3) || !s.thrMarked(4000) || s.thrMarked(3999) {
		t.Fatal("the table of a stream lost or invented a mark when it grew")
	}
}
