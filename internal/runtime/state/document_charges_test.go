//go:build !sxir_budget_controls_reference

package state

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/testing/valuetest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The tests of this file measure the operations of Document reuse at the bounds that they declare in
// internal/ir/code/exec. The operations of runs and of moving values have no reference model, so the
// conformance suites cannot state their quantities; here each worst case is built by hand, and the
// quantities are worked out from the declaration. A driver of the operations (ResumeRepeat, the
// REPEAT instruction) charges its own steps between them.

func docParser() *Parser {
	return &Parser{Input: Input{Control: NewBudgetControl(nil, runtime.Limits{Compute: 1 << 30})}, Memo: NewDocumentMemo(),
		Runs: map[RunKey]*RunRecord{}}
}

// spent returns the units that f charges on p.
func spent(p *Parser, f func()) uint64 {
	used := p.Control.Used
	f()
	return p.Control.Used - used
}

// TestAdvanceEntryMatchesItsContract runs both printed forms on random entries and logs against the
// contract of memo.splice, written out here edit by edit from the position where the entry was stored.
// The forms get the position where the entry stands after the edits and go back from it. An edit decides
// the entries at its positions at once, so no log holds one that replaced the position of the entry.
func TestAdvanceEntryMatchesItsContract(t *testing.T) {
	t.Parallel()
	valid, moved, invalid := 0, 0, 0
	for seed := range uint64(20000) {
		rng := rand.New(rand.NewPCG(seed, 66))
		const origin = 24
		x := CtxResult{Ok: true, From: int32(origin - rng.IntN(2)), Examined: uint32(origin + rng.IntN(6)), End: int32(origin + rng.IntN(3)), Far: int32(origin + rng.IntN(7)), Positional: rng.IntN(8) == 0}
		if rng.IntN(2) == 0 {
			x.Node = &valueimpl.Node{}
		}
		if rng.IntN(8) == 0 {
			x.Errs = ErrEntry(&value.SyntaxError{})
		}
		// The entry accounts for the edits before vgen; the others follow, each beside its position.
		vgen := rng.IntN(3)
		log := make([]DocEdit, vgen)
		pos, ok := origin, true
		for range rng.IntN(5) {
			var ed DocEdit
			for {
				ed.Start = rng.IntN(48)
				ed.End = ed.Start + rng.IntN(4)
				if pos < ed.Start || pos > ed.End {
					break
				}
			}
			ed.Delta = rng.IntN(5) - (ed.End - ed.Start)
			log = append(log, ed)
			if pos < ed.Start {
				ok = ok && pos+int(x.Examined)-origin <= ed.Start
				continue
			}
			ok = ok && !x.Positional && x.Errs.None()
			pos += ed.Delta
		}
		if pos < 0 {
			continue
		}
		// The table keeps the distances, so the entry reads at its new position as it did at the old one.
		d := int32(pos - origin)
		at := x
		at.From, at.Examined, at.End, at.Far = x.From+d, uint32(int32(x.Examined)+d), x.End+d, x.Far+d
		shift := int32(0)
		if x.Node != nil {
			shift = int32(rng.IntN(3))
		}
		entry := func() memoHit[*valueimpl.Node] { return docEntry(pos, at, uint32(vgen), shift) }
		want := stored(entry())
		if ok {
			want.Applied = uint32(len(log))
			if x.Node != nil {
				want.Shift += d
			}
			valid++
			if d != 0 {
				moved++
			}
		} else {
			invalid++
		}
		plain := entry()
		if got := AdvanceEntry(plain, pos, log); got != ok || !reflect.DeepEqual(stored(plain), want) {
			t.Fatalf("seed %d: plain form: %v %+v, want %v %+v, log %v", seed, got, stored(plain), ok, want, log)
		}
		p := docParser()
		budget := entry()
		if got := p.AdvanceEntry(budget, pos, log); got != ok || !reflect.DeepEqual(stored(budget), want) {
			t.Fatalf("seed %d: budget form: %v %+v, want %v %+v, log %v", seed, got, stored(budget), ok, want, log)
		}
		// Applying the edits is work of the Document, no event, and the composition under compute units
		// counts none of it, not even for the polls.
		if p.Control.Used != 0 {
			t.Fatalf("seed %d: charged %d for %d edits, want none", seed, p.Control.Used, len(log)-vgen)
		}
	}
	if valid == 0 || moved == 0 || invalid == 0 {
		t.Fatalf("%d valid cases, %d of them moved, and %d invalid ones", valid, moved, invalid)
	}
}

// TestAdvanceEntryStopsAtTheEditLimit checks that both forms apply 128 pending edits to an entry and not one
// more, which would cost more than the call that they keep.
func TestAdvanceEntryStopsAtTheEditLimit(t *testing.T) {
	t.Parallel()
	const pos = 3
	for _, n := range []int{0, 1, 128, 129} {
		log := make([]DocEdit, n)
		for i := range log {
			log[i] = DocEdit{Start: 9, End: 9, Delta: 1}
		}
		x := CtxResult{Ok: true, From: pos, Examined: pos + 1, End: pos + 1, Far: pos}
		if got := AdvanceEntry(docEntry(pos, x, 0, 0), pos, log); got != (n <= 128) {
			t.Errorf("plain form: an entry %d edits behind is valid: %v", n, got)
		}
		if got := docParser().AdvanceEntry(docEntry(pos, x, 0, 0), pos, log); got != (n <= 128) {
			t.Errorf("budget form: an entry %d edits behind is valid: %v", n, got)
		}
	}
}

func TestMemoLookupChargesItsPendingEdits(t *testing.T) {
	t.Parallel()
	lookup := func(p *Parser, k MemoKey) bool {
		e := p.memoGet(k)
		return e.found() && (e.vgen() == p.Gen || p.AdvanceEntry(e, e.pos, p.Edits[:p.Gen]))
	}
	store := func(p *Parser, k MemoKey, from, examined int) {
		p.MemoPut(k, MemoStored{CtxResult: CtxResult{Ok: true, End: int32(k.Pos + 1), From: int32(from), Examined: uint32(examined), Far: int32(k.Pos)}, Applied: p.Gen})
	}
	edit := func(p *Parser, start, end, delta int) {
		p.Edits = EditMemo(p.Memo, p.Edits, DocEdit{Start: start, End: end, Delta: delta})
		p.Gen = uint32(len(p.Edits))
	}
	t.Run("an entry that stays valid applies each edit once", func(t *testing.T) {
		p := docParser()
		k := MemoKey{Rule: 1, Pos: 10}
		store(p, k, 10, 12)
		for range 3 {
			edit(p, 20, 21, 0)
		}
		// Applying the pending edits counts nothing; the call counts the key (ChargeKey).
		if got := spent(p, func() {
			if !lookup(p, k) {
				t.Fatal("the entry examined only input before the edits")
			}
		}); got != 0 {
			t.Fatalf("first lookup charged %d", got)
		}
		if got := spent(p, func() { lookup(p, k) }); got != 0 {
			t.Fatalf("second lookup charged %d", got)
		}
	})
	t.Run("a held entry charges its pending edits on every lookup", func(t *testing.T) {
		p := docParser()
		k := MemoKey{Rule: 1, Pos: 10}
		store(p, k, 10, 12)
		// The last pending edit decides, so the lookup applies them all and the entry keeps them.
		edit(p, 20, 21, 0)
		edit(p, 20, 21, 0)
		edit(p, 11, 11, 0)
		for range 2 {
			if got := spent(p, func() {
				if lookup(p, k) {
					t.Fatal("the last edit lies in the examined input")
				}
			}); got != 0 {
				t.Fatalf("lookup charged %d", got)
			}
		}
	})
	t.Run("a scan charges nothing for the entries it passes", func(t *testing.T) {
		p := docParser()
		held, live := MemoKey{Rule: 1, Pos: 10}, MemoKey{Rule: 2, Pos: 10}
		store(p, held, 10, 12)
		store(p, live, 10, 11)
		edit(p, 11, 11, 0)
		// The newer entry heads the chain: the scan for the held entry passes it, and a lookup of a live
		// entry behind a held one passes the held one in the same way. Nothing counts.
		if got := spent(p, func() {
			if lookup(p, held) {
				t.Fatal("the edit lies in the examined input")
			}
		}); got != 0 {
			t.Fatalf("lookup of the held entry charged %d", got)
		}
		behind := MemoKey{Rule: 3, Pos: 10}
		store(p, behind, 10, 11)
		edit(p, 11, 11, 0)
		// The live entry is second now, and the held one third: nothing counts.
		if got := spent(p, func() {
			if !lookup(p, live) {
				t.Fatal("the entry examined only input before the edits")
			}
		}); got != 0 {
			t.Fatalf("lookup of the live entry charged %d", got)
		}
	})
	t.Run("an edit charges nothing", func(t *testing.T) {
		p := docParser()
		k := MemoKey{Rule: 1, Pos: 10}
		store(p, k, 10, 12)
		if got := spent(p, func() { edit(p, 10, 12, 5) }); got != 0 {
			t.Fatalf("edit charged %d", got)
		}
	})
	t.Run("a lookup applies at most the limit of pending edits", func(t *testing.T) {
		// At the limit, the lookup applies every pending edit; one more and the entry lags: the lookup
		// removes it, compares nothing, and misses, all without a unit.
		// The specification fixes the limit at 128 edits.
		const limit = 128
		for _, lag := range []int{limit, limit + 1} {
			p := docParser()
			k := MemoKey{Rule: 1, Pos: 10, Env: []any{7}}
			store(p, k, 10, 12)
			for range lag {
				edit(p, 20, 21, 0)
			}
			var found bool
			got := spent(p, func() { found = lookup(p, k) })
			// Applying the pending edits counts nothing.
			want, wantFound := uint64(0), true
			if lag > limit {
				want, wantFound = 0, false
			}
			if got != want || found != wantFound {
				t.Fatalf("%d pending edits: charged %d and found %v, want %d and %v", lag, got, found, want, wantFound)
			}
		}
	})
}

// TestMemoChainChargesAtItsBounds checks a lookup and a store on a chain longer than a lookup compares
// before it consults the index of the position: the walk compares 32 entries, the index is built
// once, and a store of a key held beyond the walk passes the chain up to it, all without a unit: the
// call pays for the lookup of its key (budget.chargeKey), however long the chain.
func TestMemoChainChargesAtItsBounds(t *testing.T) {
	t.Parallel()
	// The specification fixes the walk at 32 entries.
	const scan = 32
	const chain = scan + 8
	p := docParser()
	key := func(v int) MemoKey { return MemoKey{Rule: 1, Pos: 5, Env: []any{v}} }
	entry := MemoStored{CtxResult: CtxResult{Ok: true, End: 6, From: 5, Examined: 6, Far: 5}}
	for v := range chain {
		// A store of a new key walks the chain, and links the entry; the first store that finds more
		// entries than the walk compares builds the index, and later ones probe it.
		got := spent(p, func() {
			p.MemoPut(key(v), entry)
		})
		if got != 0 {
			t.Fatalf("the store of key %d charged %d, want 0", v, got)
		}
		if built := p.Memo.index[5] != nil; built != (v > scan) {
			t.Fatalf("after the store of key %d: index built %v, want %v", v, built, v > scan)
		}
	}
	absent := key(-1)
	for range 2 {
		got := spent(p, func() {
			if _, ok := p.MemoGet(absent); ok {
				t.Fatal("found an absent key")
			}
		})
		if got != 0 {
			t.Fatalf("a lookup with the index built charged %d, want 0", got)
		}
	}
	// The chain holds the newest entry first, so the key stored first is the last of the chain.
	got := spent(p, func() {
		p.MemoPut(key(0), entry)
	})
	if got != 0 {
		t.Fatalf("a store of the last key of the chain charged %d, want 0", got)
	}
	if e, ok := p.MemoGet(key(0)); !ok || e.End != 6 {
		t.Fatal("the store of the last key of the chain left no entry under it")
	}
}

// TestMemoStoreChargesNoSlotGrowth checks that a store charges nothing, also for the slots it adds,
// after edits that move them: growing the table is storage, not cost.
func TestMemoStoreChargesNoSlotGrowth(t *testing.T) {
	t.Parallel()
	parseState := exec.Parser()
	draft, store, splice := parseState.Op("memo.draft"), parseState.Op("memo.store"), parseState.Op("memo.splice")
	grown := 0
	for seed := range uint64(200) {
		rng := rand.New(rand.NewPCG(seed, 65))
		model := ref.New(ref.Config{LazyEdits: true})
		p := docParser()
		for range 60 {
			if rng.IntN(4) == 0 {
				start := rng.IntN(5000)
				end := start + rng.IntN(100)
				delta := rng.IntN(3000) - (end - start)
				model.Call(splice, []any{int64(start), int64(end), int64(delta)})
				p.Edits = EditMemo(p.Memo, p.Edits, DocEdit{Start: start, End: end, Delta: delta})
				p.Gen = uint32(len(p.Edits))
				continue
			}
			pos := rng.IntN(20000)
			slots := p.Memo.slotBytes + p.Memo.doc.bytes()
			got := spent(p, func() {
				p.MemoPut(MemoKey{Pos: pos}, MemoStored{CtxResult: CtxResult{Ok: true, End: int32(pos), Far: int32(pos)}, Applied: p.Gen})
			})
			if got != 0 {
				t.Fatalf("seed %d: a store at %d charged %d, want 0", seed, pos, got)
			}
			if p.Memo.slotBytes+p.Memo.doc.bytes() > slots {
				grown++
			}
			d := model.Call(draft, []any{int64(pos), true, int64(pos), false, nil, nil})[0]
			model.Call(store, []any{int64(0), int64(pos), int64(0), int64(0), d, false})
		}
	}
	if grown == 0 {
		t.Fatal("no store grew the slots")
	}
}

// TestMemoChargesMatchTheModel runs random stores, edits and lookups on the engine's lazy memo and on
// the model of a lazy memo. Neither a store nor a lookup is an event of the compute units, so each
// counts nothing; the test compares the work of each lookup, the pending edits it walks, with the bound
// of its declared cost, which the model computes (exec.QPending). The declared cost is a bound, since a
// lookup stops at the entry it finds and an entry that fails an edit stops there; the work is equal to
// it where the model is exact:
//
//   - a lookup of a key that no entry holds, live or dropped, walks no edit, and the model counts none;
//   - a lookup of the entry at the end of its chain walks every pending edit when the entry stays valid,
//     and the one pending edit that drops it when it has one;
//
// except that the model keeps the edits an entry accounts for as of its last store or lookup, while a
// memo applies an edit at once to the entries at the positions the edit replaces and the one after
// them (memo.splice). For these the model counts the edits since, which the memo does not walk again, so
// the declaration is a bound for them by design.
func TestMemoChargesMatchTheModel(t *testing.T) {
	t.Parallel()
	parseState := exec.Parser()
	lookupOp, draftOp, examineOp, storeOp, spliceOp := parseState.Op("memo.lookup"), parseState.Op("memo.draft"), parseState.Op("memo.examine"), parseState.Op("memo.store"), parseState.Op("memo.splice")
	const positions, rule = 14, 1
	var absent, valid, held, overstated, stores int
	for seed := range uint64(300) {
		rng := rand.New(rand.NewPCG(seed, 66))
		model := ref.New(ref.Config{LazyEdits: true})
		p := docParser()
		// decided holds the entries that an edit decided at once: the model counts their edits from before.
		decided := map[*memoCell]bool{}
		keyOf := func(pos, v int) MemoKey { return MemoKey{Rule: rule, Pos: pos, Env: []any{int64(v)}} }
		argsOf := func(pos, v int) []any { return []any{int64(rule), int64(pos), int64(0), int64(v)} }
		// chain returns the entries of a position in the order a lookup passes them.
		chain := func(pos int) (es []memoHit[*valueimpl.Node]) {
			p.Memo.each(func(e memoHit[*valueimpl.Node]) {
				if e.pos == pos {
					es = append(es, e)
				}
			})
			return es
		}
		holds := func(v int) func(memoHit[*valueimpl.Node]) bool {
			return func(e memoHit[*valueimpl.Node]) bool { return e.key().env[0] == any(int64(v)) }
		}
		for range 80 {
			pos, v := rng.IntN(positions), rng.IntN(2)
			args := argsOf(pos, v)
			switch op := rng.IntN(10); {
			case op < 3:
				start := rng.IntN(positions)
				end := start + rng.IntN(4)
				delta := rng.IntN(5) - (end - start)
				model.Call(spliceOp, []any{int64(start), int64(end), int64(delta)})
				p.Edits = EditMemo(p.Memo, p.Edits, DocEdit{Start: start, End: end, Delta: delta})
				p.Gen = uint32(len(p.Edits))
				p.Memo.each(func(e memoHit[*valueimpl.Node]) {
					if e.vgen() == p.Gen {
						decided[e.c] = true
					}
				})
			case op < 6:
				before := pos > 0 && rng.IntN(3) == 0
				from := pos
				if before {
					from--
				}
				examined := pos + 1 + rng.IntN(6)
				present := slices.ContainsFunc(chain(pos), holds(v))
				want := costBound(model, storeOp, args)
				got := spent(p, func() {
					x := CtxResult{Ok: true, End: int32(pos + 1), From: int32(from), Examined: uint32(examined), Far: int32(pos)}
					p.memoStore(keyOf(pos, v), draftOf(pos, &x, 0))
				})
				delete(decided, p.memoGet(keyOf(pos, v)).c)
				if got > want || !present && got != want {
					t.Fatalf("seed %d: a store at %d of a key that is %v charged %d, the model counts %d", seed, pos, map[bool]string{false: "absent", true: "present"}[present], got, want)
				}
				stores++
				d := model.Call(draftOp, []any{int64(pos), true, int64(pos + 1), false, nil, nil})[0]
				model.Call(examineOp, []any{d, before, int64(examined)})
				model.Call(storeOp, append(slices.Clone(args), d, false))
			default:
				es := chain(pos)
				at := slices.IndexFunc(es, holds(v))
				var vgen uint32
				if at >= 0 {
					vgen = es[at].vgen()
				}
				want := costBound(model, lookupOp, args)
				var found bool
				got := spent(p, func() {
					e := p.memoGet(keyOf(pos, v))
					found = e.found() && (e.vgen() == p.Gen || p.AdvanceEntry(e, e.pos, p.Edits[:p.Gen]))
				})
				if modelFound := model.Call(lookupOp, args)[1].(bool); found != modelFound {
					t.Fatalf("seed %d: a lookup at %d found %v, the model %v", seed, pos, found, modelFound)
				}
				// A lookup counts nothing: the call counts its key, and applying the edits is Document work.
				if got != 0 {
					t.Fatalf("seed %d: a lookup at %d charged %d, want none", seed, pos, got)
				}
				// work is the number of pending edits the lookup walked: every one for an entry it keeps.
				var work uint64
				if found && at >= 0 {
					work = uint64(p.Gen - vgen)
				}
				switch {
				case work > want:
					t.Fatalf("seed %d: a lookup at %d walked %d edits, more than the model counts, %d", seed, pos, work, want)
				case at < 0:
					if want != 0 {
						t.Fatalf("seed %d: a lookup at %d of an absent key walked no edit, the model counts %d", seed, pos, want)
					}
					absent++
				case at != len(es)-1:
				case decided[es[at].c]:
					if work < want {
						overstated++
					}
				case found:
					if work != want {
						t.Fatalf("seed %d: a lookup at %d of a valid entry walked %d edits, the model counts %d", seed, pos, work, want)
					}
					valid++
				case p.Gen-vgen == 1:
					// The one pending edit drops the entry.
					if want != 1 {
						t.Fatalf("seed %d: a lookup at %d of a dropped entry walked its one edit, the model counts %d", seed, pos, want)
					}
					held++
				}
				if found {
					delete(decided, es[at].c)
				}
			}
		}
	}
	// Each kind of lookup, and the case that is only a bound, occurred.
	if absent == 0 || valid == 0 || held == 0 || overstated == 0 || stores == 0 {
		t.Fatalf("lookups of absent keys %d, of valid entries %d, of dropped entries %d, bounded by design %d, stores %d", absent, valid, held, overstated, stores)
	}
}

// TestDocMoveChargesOneStep checks that doc.move places a reused value under one shift at one step
// of the Document's work, whatever the value holds, and visits no node: every stored node stays as
// it was, and the entry keeps the shifted value.
func TestDocMoveChargesOneStep(t *testing.T) {
	if !DocumentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	t.Parallel()
	moved := func(p *Parser, e memoHit[*valueimpl.Node]) uint64 { return spent(p, func() { p.shiftResult(e) }) }
	edited := func(n int) *Parser {
		p := docParser()
		for range n {
			p.Edits = append(p.Edits, DocEdit{Delta: 1})
		}
		p.Gen = uint32(n)
		return p
	}
	leaf := func(start, end int32) *valueimpl.Node { return nodes.Ptr(nodes.Data{Start: start, End: end}) }
	many := make([]*valueimpl.Node, 1025)
	for i := range many {
		many[i] = leaf(3, 3)
	}
	shared, sharedEmpty := leaf(3, 4), leaf(3, 3)
	g := nodes.Ptr(nodes.Data{Start: 2, End: 3}.WithElems([]*valueimpl.Node{leaf(2, 3)}))
	for _, c := range []struct {
		name string
		n    *valueimpl.Node
	}{
		{"an empty root", leaf(3, 3)},
		{"a tree of non-empty nodes", nodes.Ptr(valueimpl.NewData(nil, 2, 5, 0).WithFields(valueimpl.Fields{{Name: "f", Value: leaf(4, 5)}}).WithElems([]*valueimpl.Node{leaf(2, 3), leaf(3, 4)}))},
		{"a shared node with children", nodes.Ptr(nodes.Data{Start: 2, End: 3}.WithElems([]*valueimpl.Node{g, g}))},
		{"a shared empty node", nodes.Ptr(nodes.Data{Start: 3, End: 3}.WithElems([]*valueimpl.Node{sharedEmpty, sharedEmpty, sharedEmpty}))},
		{"a shared node", nodes.Ptr(valueimpl.NewData(nil, 2, 5, 0).WithFields(valueimpl.Fields{{Name: "f", Value: shared}}).WithElems([]*valueimpl.Node{shared, shared}))},
		{"an empty node with a field", nodes.Ptr(valueimpl.NewData(nil, 3, 3, 0).WithFields(valueimpl.Fields{{Name: "f", Value: "x"}}))},
		{"many empty children", nodes.Ptr(nodes.Data{Start: 3, End: 4}.WithElems(many))},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := edited(3)
			before := snapshotData(c.n)
			e := docEntry(nodeStart(c.n), CtxResult{Node: c.n, Ok: true}, 0, 5)
			if got := moved(p, e); got != 1 {
				t.Fatalf("charged %d, want 1", got)
			}
			if !e.value().IsShift() || valueimpl.Target(e.value()) != c.n || e.value().Start() != int(nodes.D(c.n).Start)+5 || e.shift() != 0 {
				t.Fatalf("the entry holds %v at %d with shift %d left, want the value under a shift of 5", valueimpl.Target(e.value()) == c.n, e.value().Start(), e.shift())
			}
			if after := snapshotData(c.n); !reflect.DeepEqual(after, before) {
				t.Fatal("placing the shift changed a stored node")
			}
		})
	}
	t.Run("an entry with no value takes no shift", func(t *testing.T) {
		if e := docEntry(0, CtxResult{Ok: true}, 0, 1); e.shift() != 0 {
			t.Fatalf("shift %d, which a call would place and charge", e.shift())
		}
	})
}

// snapshotData returns the representations of the nodes reachable from n, in the order of a walk.
func snapshotData(n *valueimpl.Node) []nodes.Data {
	var out []nodes.Data
	var walk func(n *valueimpl.Node)
	walk = func(n *valueimpl.Node) {
		if n == nil {
			return
		}
		out = append(out, *nodes.D(n))
		for _, c := range valuetest.Elems(nodes.D(n)) {
			walk(c)
		}
		for _, f := range nodes.D(n).AppendFields(nil) {
			if c, ok := f.Value.(*valueimpl.Node); ok {
				walk(c)
			}
		}
	}
	walk(n)
	return out
}

// oldRun returns n elements of length 2 from position 0, each with the expectations exp.
func oldRun(n int, exp []ExpID) []RunElem {
	elems := make([]RunElem, n)
	for i := range elems {
		s := 2 * i
		elems[i] = RunElem{Start: s, end: s + 2, From: s, examined: s + 2, far: s + 2, exp: exp}
	}
	return elems
}

// mergeUnits returns what merging exp at far charges, on a parser in the state of p.
func mergeUnits(far int, exp []ExpID) uint64 {
	p := docParser()
	return spent(p, func() { p.MergeExpected(far, exp) })
}

// events returns the units that f charges on p that are events of the parse: those outside the free
// regions of the work of the Document.
func events(p *Parser, f func()) uint64 {
	used, doc := p.Control.Used, p.Control.Doc
	f()
	return (p.Control.Used - used) - (p.Control.Doc - doc)
}

// tailWork returns the units of work of the Document and the steps (budget.poll) that run.tail does to
// take, after the last of the gen edits, the n elements of the run that the parse before recorded, with
// their values, and how many it took.
func tailWork(edits []DocEdit, gen uint32, n int) (doc, polls uint64, took int) {
	p := docParser()
	p.Edits, p.Gen = edits, gen
	ed := edits[gen-1]
	r := RunState{J: 0, Max: -1, EditStart: ed.Start, EditEnd: ed.End, EditDelta: ed.Delta, EditShift: ed.Delta}
	vals := make([]*valueimpl.Node, n)
	for i := range vals {
		vals[i] = nodes.Ptr(nodes.Data{Start: int32(2 * i), End: int32(2*i + 2)})
	}
	r.SetOld(oldRun(n, nil), vals)
	d, since := p.Control.Doc, p.Control.SinceCheck
	took = p.RunTail(&r)
	return p.Control.Doc - d, p.Control.SinceCheck - since, took
}

// The operations of runs count no event (spec/runtime/documents.md, "Work of a Document Parse"): what
// a run reuses is not an event, as the take of a record skips the iterations it stands for, and the
// bookkeeping of the expectations and the examined input of its elements is work of the Document.
func TestRunOperationsChargeNoEvent(t *testing.T) {
	t.Parallel()
	exp := []ExpID{1, 2, 3}
	run := func(old []RunElem, e DocEdit) RunState {
		r := RunState{J: -1, Max: -1, EditStart: e.Start, EditEnd: e.End, EditDelta: e.Delta, EditShift: e.Delta}
		r.SetOld(old, nil)
		return r
	}
	t.Run("run.start and run.begin", func(t *testing.T) {
		p := docParser()
		p.LastRuns = map[RunKey]*RunRecord{{Site: 1}: {Elems: oldRun(1000, nil)}}
		p.Edits, p.Gen = []DocEdit{{Start: 100, End: 101}}, 1
		p.LastRuns[RunKey{Site: 1}].gen = 0
		var r RunState
		if got := events(p, func() { p.RunStart(&r, 1, 0, -1, true, false); p.RunBegin(&r) }); got != 0 || r.OldLen() != 1000 {
			t.Fatalf("charged %d, took over %d elements", got, r.OldLen())
		}
		if _, ok := p.LastRuns[RunKey{Site: 1}]; ok {
			t.Fatal("the record of the parse before can be taken again")
		}
	})
	t.Run("run.prefix", func(t *testing.T) {
		p := docParser()
		r := run(oldRun(2, exp), DocEdit{Start: 2, End: 3})
		if got := events(p, func() {
			if n := p.RunPrefix(&r); n != 1 {
				t.Fatalf("took %d elements of the prefix, want the one that examined only input before the edit", n)
			}
		}); got != 0 {
			t.Fatalf("charged %d", got)
		}
		if p.Farthest != 2 || len(p.Exp)-p.ExpBase != 1 || p.Stats.Reused != 1 || p.Resumed != 1 || p.Pos != 2 {
			t.Fatalf("replayed far %d, %d items, reused %d, resumed %d, at %d", p.Farthest, len(p.Exp)-p.ExpBase, p.Stats.Reused, p.Resumed, p.Pos)
		}
		if got := events(p, func() {
			if n := p.RunPrefix(&r); n != 0 {
				t.Fatalf("took %d elements that examined the edit", n)
			}
		}); got != 0 {
			t.Fatalf("end of prefix charged %d", got)
		}
	})
	t.Run("run.resync", func(t *testing.T) {
		for _, at := range []int{0, 511, 1022} {
			p := docParser()
			r := run(oldRun(1023, nil), DocEdit{Start: -1, End: -1})
			r.Shiftable = true
			p.Pos = 2 * at
			if got := events(p, func() {
				if !p.RunResync(&r) || r.J != at {
					t.Fatalf("no resynchronization at %d: j = %d", at, r.J)
				}
			}); got != 0 {
				t.Fatalf("at %d: charged %d", at, got)
			}
		}
	})
	t.Run("run.tail takes the elements after the edit moved", func(t *testing.T) {
		p := docParser()
		p.Edits, p.Gen = []DocEdit{{Start: 0, End: 0, Delta: 2}}, 1
		r := run(oldRun(1, exp), p.Edits[0])
		r.J = 0
		if got := events(p, func() {
			if n := p.RunTail(&r); n != 1 {
				t.Fatalf("took %d elements after the edit, want 1", n)
			}
		}); got != 0 {
			t.Fatalf("charged %d", got)
		}
		// The element moves to 2 through 4, so its expectations merge at 4; the old run, which the
		// record of this run shares under the shift of the edit, does not change.
		if p.Farthest != 4 || p.Pos != 4 || r.T != 1 || r.OldElems()[0].Start != 0 {
			t.Fatalf("far %d, position %d, %d taken, the old element starts at %d", p.Farthest, p.Pos, r.T, r.OldElems()[0].Start)
		}
	})
	t.Run("run.tail takes a span at one step whatever its length", func(t *testing.T) {
		// The elements were recorded in the parse after the second edit: the take shares the span
		// under the shift of the third at one step, whatever the span holds, and does no work of the
		// Document on the values, which the list of the run places under the shift whole (runListOf).
		// The reference build of R190 takes a step for each element.
		edits := []DocEdit{{Start: 0, End: 0, Delta: 1}, {Start: 0, End: 0, Delta: 1}, {Start: 0, End: 0, Delta: 2}}
		doc1, polls1, took1 := tailWork(edits, 3, 1)
		doc, polls, took := tailWork(edits, 3, 1000)
		wantPolls := polls1
		if FlatDocumentRuns {
			// The count of steps since the last check starts again at each check, one in every
			// BudgetCheckInterval steps, and tailWork starts it at 0.
			wantPolls = (polls1 + 999) % BudgetCheckInterval
		}
		if took1 != 1 || took != 1000 || doc != doc1 || doc1 != 0 || polls != wantPolls {
			t.Fatalf("a span of 1000 took %d elements, %d units of work of the Document and %d steps; a span of 1 took %d, %d and %d",
				took, doc, polls, took1, doc1, polls1)
		}
	})
	t.Run("run.list shares the span after the edit under its shift", func(t *testing.T) {
		// A run of 40 elements that takes the prefix before an insertion at 20, evaluates one element
		// there and takes the rest after it: its list reads the old values after the edit at their moved
		// positions, and no stored node changes.
		const n = 40
		p := docParser()
		p.Edits, p.Gen = []DocEdit{{Start: 20, End: 20, Delta: 2}}, 1
		vals := make([]*valueimpl.Node, n)
		for i := range vals {
			vals[i] = nodes.Ptr(nodes.Data{Start: int32(2 * i), End: int32(2*i + 2)})
		}
		// The record of the parse before the edit.
		p.LastRuns = map[RunKey]*RunRecord{{Site: 1}: {Elems: oldRun(n, nil), Vals: vals}}
		var r RunState
		p.RunStart(&r, 1, 0, -1, true, false)
		r.Build = true
		taken := 0
		for p.RunMore(&r) {
			if k := p.RunTake(&r); k > 0 {
				taken += k
				continue
			}
			p.RunBegin(&r)
			if p.Pos >= 2*n+2 {
				// The end of the text: the element fails and the repetition ends.
				p.RunEnd(&r, false, nil)
				break
			}
			if p.Pos != 20 {
				t.Fatalf("the run evaluated an element at %d, after taking %d old elements", p.Pos, taken)
			}
			// The element at the insertion, which examined it; the run is back in step after it.
			v := nodes.Ptr(nodes.Data{Start: int32(p.Pos), End: int32(p.Pos + 2)})
			p.Pos += 2
			p.RunEnd(&r, true, v)
			p.KidStack = append(p.KidStack, v)
		}
		p.RunFinish(&r)
		list := p.RunList(&r, 0, false)
		// The start of each element as a reader sees it: the stored node's, plus the distance of its
		// place in the list and of a shift object that holds it.
		var starts []int
		for _, r := range nodes.D(list).All() {
			t, d := valueimpl.Follow(r.Node, r.Dist)
			starts = append(starts, int(nodes.D(t).Start+d))
		}
		if taken != n || len(starts) != n+1 {
			t.Fatalf("took %d old elements, the list has %d values; want %d and %d", taken, len(starts), n, n+1)
		}
		for i, s := range starts {
			if s != 2*i {
				t.Fatalf("value %d of the list starts at %d, want %d", i, s, 2*i)
			}
		}
		for i, v := range vals {
			if nodes.D(v).Start != int32(2*i) {
				t.Fatalf("the stored value %d moved to %d", i, nodes.D(v).Start)
			}
		}
		if rec := p.Runs[r.Key]; rec == nil || rec.Len() != n+1 || len(RunValues(p, rec)) != n+1 {
			t.Fatalf("the run was not recorded with its %d elements and values", n+1)
		}
	})
	t.Run("run.end records the element and its kept expected items", func(t *testing.T) {
		p := docParser()
		var r RunState
		r.J = -1
		p.LastKept = []ExpID{1, 2, 4}
		p.RunBegin(&r)
		p.Exp = append(p.Exp, 1, 2, 3)
		p.Pos = 2
		if got := events(p, func() { p.RunEnd(&r, true, nil) }); got != 0 {
			t.Fatalf("charged %d", got)
		}
		if r.Mid.Len() != 1 || !slices.Equal(r.Mid.Last[0].exp, []ExpID{1, 2, 3}) || r.Count != 1 {
			t.Fatalf("recorded %+v, count %d", r.Mid, r.Count)
		}
	})
	t.Run("run.finish", func(t *testing.T) {
		p := docParser()
		r := RunState{K: 40, J: 60, T: 30, Mid: RunBuilder{Last: oldRun(5, nil)}, Post: RunBuilder{Last: oldRun(7, nil)}, Count: 82}
		r.SetOld(oldRun(100, nil), nil)
		if got := events(p, func() { p.RunFinish(&r) }); got != 0 || p.Runs[r.Key].Len() != 40+5+30+7 {
			t.Fatalf("charged %d", got)
		}
		r = RunState{K: minRecordedLen - 1, J: -1, Count: minRecordedLen - 1, Key: RunKey{Site: 2}}
		r.SetOld(oldRun(100, nil), nil)
		if got := events(p, func() { p.RunFinish(&r) }); got != 0 || p.Runs[r.Key] != nil {
			t.Fatalf("a short run charged %d or was recorded", got)
		}
	})
	// An iteration is no event (spec/runtime/parsing.md#compute-units): the element evaluated here
	// matches no input and builds nothing, so the resumed run counts nothing at all.
	t.Run("a resumed run counts nothing for its reuse and its iterations", func(t *testing.T) {
		p := docParser()
		p.Runs[RunKey{Site: 1}] = &RunRecord{Elems: oldRun(1000, nil), Vals: make([]*valueimpl.Node, 1000)}
		evaluated := 0
		rs := &RunSite{Id: 1, Min: 0, Max: -1, Build: true, M: func(p *Parser) (*valueimpl.Node, bool) { evaluated++; return nil, false },
			Value: func(_ *Parser, v *valueimpl.Node, _ int) *valueimpl.Node { return v }}
		var ok bool
		if got := events(p, func() { _, ok = p.ResumeRepeat(rs) }); got != 0 || !ok || evaluated != 1 || p.Pos != 2000 {
			t.Fatalf("charged %d (ok %v, %d evaluated, at %d); want none", got, ok, evaluated, p.Pos)
		}
	})
}

// costBound returns the bound of the declared cost of a call of op with args in the state of model.
func costBound(model *ref.Model, op *code.Op, args []any) uint64 {
	n := int64(op.Cost.Const)
	for _, term := range op.Cost.Terms {
		n += int64(term.Coef) * model.Quantity(term.Quantity, op, args)
	}
	return uint64(n)
}
