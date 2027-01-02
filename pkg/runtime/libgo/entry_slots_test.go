package libgo

import (
	"fmt"
	"maps"
	"math"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// slotsForm is what the tests read of the slots of a memo: whether they are kept by entry, their number by
// entry with that of the entries of the map that finds them, their number by position, and the bytes that
// Memory counts for them.
type slotsForm struct {
	byEntry               bool
	heads, where, slots   int
	bytes                 uint64
	indexes               int
	indexBytes, indexHeld uint64
	// cleared reports whether the storage of the slots by entry holds no entry past them.
	cleared bool
}

// formMemo is a memo of the library under the tests of the two forms of its slots. The lookup returns the cell
// of the entry, or nil.
type formMemo struct {
	thrStore, memoStore, get func(rule, pos int) *memoCell
	form                     func() slotsForm
	lines                    func() []string
	// next ends the parse and begins another one on the storage that it leaves.
	next func()
	// prune, if not nil, makes a position the floor of the memo.
	prune func(floor int)
}

// readForm returns the form of the slots of t.
func readForm[V comparable](t *memoTable[V]) slotsForm {
	few, bare := &t.few, *t
	bare.few, bare.slotBytes = entrySlots[uint64]{}, 0
	f := slotsForm{byEntry: few.used(), heads: len(few.heads), where: len(few.where), slots: len(t.slots), bytes: t.tableBytes() - bare.tableBytes(),
		indexes: len(t.index), indexBytes: t.indexBytes,
		cleared: !slices.ContainsFunc(few.heads[len(few.heads):cap(few.heads)], func(link uint64) bool { return link != 0 })}
	for _, ix := range t.index {
		f.indexHeld += indexBytes(ix)
	}
	return f
}

// nodeFormMemo is the memo of a parse to nodes of n offsets.
func nodeFormMemo(n int, limited, stream bool) formMemo {
	p := &Parser{}
	begin := func() {
		memo := p.memo
		*p = Parser{n: n, memo: memo}
		if stream {
			p.n, p.Stream = 0, &streamInput{bs: make([]byte, n+1)}
		}
		if limited {
			p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 40}))
		}
	}
	begin()
	get := func(rule, pos int) *memoCell { return p.memoGet(rule, pos, 0, nil, false).c }
	m := formMemo{
		thrStore: func(rule, pos int) *memoCell {
			p.thrStore(rule, 0, nil, draftAt[*valueimpl.Node](pos, nil, true, pos, false))
			return get(rule, pos)
		},
		memoStore: func(rule, pos int) *memoCell {
			p.memoStore(rule, 0, nil, false, draftAt[*valueimpl.Node](pos, nil, true, pos, false))
			return get(rule, pos)
		},
		get:   get,
		form:  func() slotsForm { return readForm(&p.memo.memoTable) },
		lines: func() []string { return p.memoLines() },
		next: func() { // as Parser.release does
			b := newKeepBudget()
			p.memo.reset(&b)
			begin()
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
	get := func(rule, pos int) *memoCell { return p.memoGet(rule, pos, 0, nil, false).c }
	return formMemo{
		thrStore: func(rule, pos int) *memoCell {
			p.thrStore(rule, 0, nil, draftAt[any](pos, nil, true, pos, false))
			return get(rule, pos)
		},
		memoStore: func(rule, pos int) *memoCell {
			p.memoStore(rule, 0, nil, false, draftAt[any](pos, nil, true, pos, false))
			return get(rule, pos)
		},
		get:   get,
		form:  func() slotsForm { return readForm(&p.tmemo) },
		lines: func() []string { return p.memoLines() },
		next:  func() { p.recycle(); begin() },
	}
}

// formMemos are the memos of parses of n offsets, by the paths that they take.
func formMemos(n int) map[string]formMemo {
	return map[string]formMemo{
		"nodes":                      nodeFormMemo(n, false, false),
		"nodes under a memory limit": nodeFormMemo(n, true, false),
		"nodes of a stream":          nodeFormMemo(n, false, true),
		"typed":                      typedFormMemo(n, false),
		"typed under a memory limit": typedFormMemo(n, true),
	}
}

// TestMemoTurnsDense checks the step from the slots by entry to the slots by position. A memo of threshold
// entries holds one slot for each position with an entry, however far apart they are, and counts it and its
// map entry. The first store of any other rule, at a position of its own or at the start of a threshold
// entry, gives every position its slot; the count returns what the slots by entry took and holds those by position alone.
// The hash index of a long chain stays the index of its position, and every entry stays where a lookup
// finds it. The report lists the entries in the order of their positions in both forms.
func TestMemoTurnsDense(t *testing.T) {
	const n = 1 << 20
	for _, memoized := range []int{9, 7, n} {
		for name, m := range formMemos(n) {
			t.Run(fmt.Sprintf("%s, memoized rule at %d", name, memoized), func(t *testing.T) {
				model := map[[2]int]*memoCell{}
				put := func(store func(rule, pos int) *memoCell, rule, pos int) {
					t.Helper()
					e := store(rule, pos)
					if e == nil {
						t.Fatalf("the store of rule %d at %d keeps no entry", rule, pos)
					}
					model[[2]int{rule, pos}] = e
				}
				check := func(when string, bytes uint64) {
					t.Helper()
					for k, e := range model {
						if got := m.get(k[0], k[1]); got != e {
							t.Fatalf("%s: the lookup of rule %d at %d returns %p, want %p", when, k[0], k[1], got, e)
						}
					}
					for _, pos := range []int{0, 1, 4095, n - 1} {
						if m.get(1, pos) != nil {
							t.Fatalf("%s: the lookup at %d, which holds no entry, returns one", when, pos)
						}
					}
					f := m.form()
					if f.bytes != bytes {
						t.Fatalf("%s: the memo counts %d bytes for its slots, want %d", when, f.bytes, bytes)
					}
					if f.indexes != 1 || f.indexBytes != f.indexHeld {
						t.Fatalf("%s: %d hash indexes of %d bytes, counted as %d, want that of the long chain", when, f.indexes, f.indexHeld, f.indexBytes)
					}
					lines, last := m.lines(), -1
					if len(lines) != len(model) {
						t.Fatalf("%s: the report lists %d entries, want %d", when, len(lines), len(model))
					}
					for _, line := range lines {
						var pos int
						if _, err := fmt.Sscanf(line, "entry %d:", &pos); err != nil || pos < last {
							t.Fatalf("%s: the report lists %q after position %d (%v)", when, strings.TrimSpace(line), last, err)
						}
						last = pos
					}
				}
				starts := []int{n - 5, 7, 500_000, 4096}
				for _, pos := range starts {
					put(m.thrStore, 1, pos)
				}
				for rule := 2; rule < 2+3*memoScan; rule++ {
					put(m.thrStore, rule, 4096)
				}
				put(m.thrStore, 100, 7)
				m.get(1, 4096) // the oldest entry of the long chain: past the walk, so its index is made
				check("by entry", uint64(len(starts))*(memoSlotBytes+entryPlaceBytes))
				if f := m.form(); !f.byEntry || f.slots != 0 || f.heads != len(starts) {
					t.Fatalf("a memo of threshold entries at %d positions has the form %+v", len(starts), f)
				}
				put(m.memoStore, 101, memoized)
				dense := max(memoized, n-5) + 1
				if f := m.form(); f.byEntry || f.slots != dense || f.heads != 0 || f.indexes != 1 || f.indexBytes != f.indexHeld || !f.cleared {
					t.Fatalf("the store of a memoized rule at %d leaves the form %+v, want %d slots by position and the index of the long chain", memoized, f, dense)
				}
				check("dense", uint64(dense)*memoSlotBytes)
				put(m.thrStore, 1, 8)
				if f := m.form(); f.byEntry {
					t.Fatal("a threshold entry is kept apart in a memo that has slots by position")
				}
				check("dense, with another threshold entry", uint64(dense)*memoSlotBytes)
			})
		}
	}
}

// TestMemoFormAcrossParses compares the memo with a model of its entries after every step that changes it:
// the stores of threshold entries and of memoized rules, which grow it and make it dense, the prune of a
// stream, and the end of a parse, whose storage the next parse takes in either form.
func TestMemoFormAcrossParses(t *testing.T) {
	const n = 4096
	for name, m := range formMemos(n) {
		t.Run(name, func(t *testing.T) { testMemoFormAcrossParses(t, m, n) })
	}
}

func testMemoFormAcrossParses(t *testing.T, m formMemo, n int) {
	const memoized = 1000 // the number of the first memoized rule; those below are threshold rules
	rng := rand.New(rand.NewSource(1))
	model, last := map[[2]int]*memoCell{}, map[[2]int]*memoCell{}
	floor := 0
	check := func(step string) {
		t.Helper()
		f := m.form()
		want := uint64(f.slots) * memoSlotBytes
		if f.byEntry {
			positions := map[int]bool{}
			for k := range model {
				positions[k[1]] = true
				if k[0] >= memoized {
					t.Fatalf("%s: a memo kept by entry holds the entry of memoized rule %d at %d", step, k[0], k[1])
				}
			}
			if f.slots != 0 || f.heads != len(positions) || f.where != len(positions) {
				t.Fatalf("%s: the form %+v for %d positions", step, f, len(positions))
			}
			want = uint64(len(positions)) * (memoSlotBytes + entryPlaceBytes)
		} else if f.heads != 0 || f.where != 0 {
			t.Fatalf("%s: a memo that is not kept by entry has the form %+v", step, f)
		}
		if f.bytes != want {
			t.Fatalf("%s: the memo counts %d bytes for its slots, want %d", step, f.bytes, want)
		}
		if f.indexBytes != f.indexHeld || !f.cleared {
			t.Fatalf("%s: the form %+v counts other indexes than it has, or holds entries past its slots", step, f)
		}
		for k, e := range model {
			if got := m.get(k[0], k[1]); got != e {
				t.Fatalf("%s: the lookup of rule %d at %d returns %p, want %p", step, k[0], k[1], got, e)
			}
		}
		for k := range last {
			if _, ok := model[k]; !ok && m.get(k[0], k[1]) != nil {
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
			rule, chain, put, step := rng.Intn(4), 1, m.thrStore, "store of a threshold rule"
			if rng.Intn(100) < share {
				rule, put, step = rule+memoized, m.memoStore, "store of a memoized rule"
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
		last, model, floor = model, map[[2]int]*memoCell{}, 0
		m.next()
		if f := m.form(); f.byEntry || f.slots != 0 {
			t.Fatalf("parse %d leaves the form %+v to the next one, want an empty memo", parse, f)
		}
		check(fmt.Sprintf("end of parse %d", parse))
	}
	if len(reused) != 4 || turned == 0 {
		t.Fatalf("the parses do not take the storage of each form for each form (%v), or no store makes a memo dense (%d)", reused, turned)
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

// mapWalk follows the steps that a walk over a map takes: one for each entry that the map has room for,
// which is the largest number that it held since it was made.
type mapWalk struct {
	made uintptr // the identity of the map
	room int
	news int // the maps made after the first
}

// steps returns the steps of a walk over m, a map, now.
func (w *mapWalk) steps(m any) int {
	v := reflect.ValueOf(m)
	if v.Pointer() != w.made {
		if w.made != 0 {
			w.news++
		}
		w.made, w.room = v.Pointer(), 0
	}
	w.room = max(w.room, v.Len())
	return w.room
}

// TestMemoPruneSteps counts the steps that the prunes of a stream take in the map of the slots by entry. After
// one element with many entries the rest of the stream walks no more than its own stores and input ask for, and
// not the room that the long element took. A stream whose elements are short, of whatever length, keeps the
// map that it has.
func TestMemoPruneSteps(t *testing.T) {
	const window, prunes = 1024, 2000
	run := func(first int, stores func(i int) int) (steps, stored int, w mapWalk) {
		var f entrySlots[int]
		element := func(n, units int) {
			for i := range n {
				*f.need(i) = i + 1
			}
			stored += n
			steps += w.steps(f.where)
			f.prune(units, func(int) {})
			w.steps(f.where)
		}
		element(first, max(first, window))
		for i := range prunes {
			element(stores(i), window)
		}
		return steps, stored, w
	}
	few := func(int) int { return 3 }
	if steps, stored, w := run(200_000, few); steps > 4*stored+window*prunes || w.news != 1 {
		t.Errorf("%d prunes after an element of 200000 entries take %d steps for %d stores, want at most four for each store and %d for each prune; %d maps made after the first, want 1", prunes, steps, stored, window, w.news)
	}
	if _, _, w := run(window, func(i int) int { return i * 7 % (window + 1) }); w.news != 0 {
		t.Errorf("the prunes of a stream of short elements make %d maps, want none", w.news)
	}
	if steps, stored, w := run(5000, func(int) int { return 5000 }); steps != stored || w.news != 0 {
		t.Errorf("the prunes of equal elements take %d steps for %d stores and make %d maps, want a step for each store and none", steps, stored, w.news)
	}
}

// TestMemoPruneDrains follows a memo whose entries were all stored ahead of the first prune, so that each prune
// drops a few and the rest stay. The map goes down with them: it never keeps room for more than four times what
// it holds, but for mapRoomKept entries, and the entries that its new maps take over are under a third of those
// dropped.
func TestMemoPruneDrains(t *testing.T) {
	const window, stored = 1024, 200_000
	var f entrySlots[int]
	for i := range stored {
		*f.need(8 * i) = i + 1
	}
	made, room, copied, dropped := reflect.ValueOf(f.where).Pointer(), stored, 0, 0
	for floor := 0; len(f.heads) > 0; floor += window {
		held := len(f.heads)
		f.prune(window, func(int) { dropped++ })
		if m := reflect.ValueOf(f.where).Pointer(); m != made {
			made, room = m, len(f.heads)
			copied += room
		}
		if room > mapRoomKept && room > 4*held {
			t.Fatalf("the prune at %d keeps a map with room for %d entries, of which it had %d", floor, room, held)
		}
	}
	if dropped != stored || copied == 0 || copied > stored/3 {
		t.Errorf("the prunes drop %d of %d entries and copy %d, want all and up to a third", dropped, stored, copied)
	}
}

// TestMemoPruneModel compares the slots by entry with a map of positions over random stores and prunes, among them
// prunes shorter and longer than the number of slots, with the floor passing the end of the 32-bit positions.
func TestMemoPruneModel(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	f := entrySlots[int]{floor: math.MaxInt32 - 20_000}
	model := map[int]int{}
	short, long, wrapped := 0, 0, false
	for step := 1; step < 4000; step++ {
		for range rng.Intn(20) {
			pos := rng.Intn(500)
			*f.need(pos) = step
			model[pos] = step
		}
		k := 1 + rng.Intn(1<<rng.Intn(9))
		if k < len(model) {
			short++
		} else {
			long++
		}
		var want, got []int
		moved := map[int]int{}
		for pos, v := range model {
			if pos < k {
				want = append(want, v)
			} else {
				moved[pos-k] = v
			}
		}
		f.prune(k, func(v int) { got = append(got, v) })
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(want, got) {
			t.Fatalf("step %d: a prune by %d drops %v, want %v", step, k, got, want)
		}
		model, wrapped = moved, wrapped || f.floor < 0
		held := map[int]int{}
		last := -1
		f.each(func(pos, v int) {
			if pos <= last {
				t.Fatalf("step %d: position %d after %d", step, pos, last)
			}
			held[pos], last = v, pos
		})
		if !maps.Equal(held, model) || f.last() != last || len(f.heads) != len(model) || len(f.ats) != len(model) || len(f.where) != len(model) {
			t.Fatalf("step %d: the memo holds %v (%d slots, %d places in the map, the last at %d), want %v", step, held, len(f.heads), len(f.where), f.last(), model)
		}
		if slices.ContainsFunc(f.heads[len(f.heads):cap(f.heads)], func(v int) bool { return v != 0 }) {
			t.Fatalf("step %d: the storage holds entries past the slots", step)
		}
	}
	if short < 100 || long < 100 || !wrapped {
		t.Fatalf("%d prunes shorter than the slots, %d longer, past the end of the positions: %t; want all", short, long, wrapped)
	}
}

// streamMemoOf returns a stream parser whose memo holds n positions with a threshold entry, every eighth one, and
// a hash index at each of them.
func streamMemoOf(n int) *Parser {
	p := &Parser{Stream: &streamInput{}}
	t := &p.memo
	t.index = make(map[int]memoIndex[memoCell])
	for i := range n {
		p.thrStore(1, 0, nil, draftAt[*valueimpl.Node](8*i, nil, true, 8*i, false))
		ix := memoIndex[memoCell]{1: t.cellOf(*t.few.at(8 * i))}
		t.index[8*i] = ix
		t.indexBytes += indexBytes(ix)
	}
	return p
}

// TestMemoPruneSurvivors counts the steps of the prunes of a stream by the entries that stay: however many
// positions are ahead of them, they take at most a constant for each position of the window and each entry that
// they drop.
func TestMemoPruneSurvivors(t *testing.T) {
	const window, prunes = 1024, 16
	for _, n := range []int{1 << 8, 1 << 12, 1 << 20} {
		p := streamMemoOf(n)
		m := &p.memo
		for i := range prunes {
			held := len(m.few.heads)
			room, ixRoom := max(m.few.room, held), max(m.indexRoom, held)
			if steps := m.few.prune(window, func(uint64) {}); steps > 6*window {
				t.Fatalf("prune %d takes %d steps over the slots by entry with %d held (room %d), want at most %d", i, steps, held, room, 6*window)
			}
			if steps := pruneIndexes(&m.index, &m.indexBytes, &m.indexRoom, i*window, (i+1)*window); steps > 2*window {
				t.Fatalf("prune %d takes %d steps over the indexes with %d held (room %d), want at most %d", i, steps, held, ixRoom, 2*window)
			}
			if want := max(0, n-(i+1)*window/8); len(m.few.heads) != want || len(m.index) != want {
				t.Fatalf("prune %d: %d slots and %d indexes stay, want %d", i, len(m.few.heads), len(m.index), want)
			}
		}
	}
}

// TestMemoPruneKeepsIndexes checks that the indexes of the positions that stay outlive the map that holds them: a
// prune goes on with a new one when the indexes before are gone, and counts the bytes of those that it holds.
func TestMemoPruneKeepsIndexes(t *testing.T) {
	const n, stay = 5000, 10
	p := streamMemoOf(n)
	index := &p.memo.index
	made := reflect.ValueOf(*index).Pointer()
	for i, floor := range []int{8 * (n - stay), 8*(n-stay) + 8} {
		p.pruneStreamMemo(floor)
		var bytes uint64
		for j := range stay - i {
			c := p.memo.cellOf(*p.memo.few.at(8 * j))
			ix := (*index)[floor+8*j]
			if len(ix) != 1 || ix[1] != c {
				t.Fatalf("prune %d: the index of the position %d is %v, want that of its entry %p", i, floor+8*j, ix, c)
			}
			bytes += indexBytes(ix)
		}
		if len(*index) != stay-i || p.memo.indexBytes != bytes {
			t.Fatalf("prune %d: %d indexes, counted as %d bytes, want %d of %d", i, len(*index), p.memo.indexBytes, stay-i, bytes)
		}
	}
	if reflect.ValueOf(*index).Pointer() == made {
		t.Fatalf("a map that held %d indexes stays for %d", n, stay)
	}
}

// TestMemoIndexAfterPrune checks that the hash index of a long chain follows the stores after a prune: every rule
// has one entry at the position, also one whose entry a store among the first of the chain replaced.
func TestMemoIndexAfterPrune(t *testing.T) {
	for _, limited := range []bool{false, true} {
		m := nodeFormMemo(4096, limited, true)
		m.thrStore(1, 5)
		m.prune(1000)
		const pos = 1500
		model := map[int]*memoCell{}
		for r := range 40 {
			model[r] = m.thrStore(r, pos)
		}
		m.get(0, pos) // makes the index
		model[39] = m.thrStore(39, pos)
		for r := 40; r < 80; r++ {
			model[r] = m.thrStore(r, pos)
		}
		for r, c := range model {
			if m.get(r, pos) != c {
				t.Errorf("limited=%t: the lookup of rule %d gives another entry", limited, r)
			}
		}
		if n := len(m.lines()); n != len(model) {
			t.Errorf("limited=%t: the memo holds %d entries, want %d", limited, n, len(model))
		}
	}
}
