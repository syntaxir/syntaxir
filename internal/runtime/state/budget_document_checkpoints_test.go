//go:build !sxir_budget_controls_reference

package state_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/statetest"
	"syntaxir.dev/sxir/internal/testing/valuetest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// interruptAt makes the k-th reservation of c the one that observes a canceled context, so that the
// units that the work of a Document reserves can still be told apart by where an interruption
// leaves it, although no Compute limit counts them: the work keeps advancing the poll counter.
func interruptAt(c *state.BudgetControl, k uint64) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Ctx = ctx
	c.SinceCheck = state.BudgetCheckInterval - k
}

func TestBudgetDocumentMemoReplayAtomicReservation(t *testing.T) {
	t.Parallel()
	edits := []state.DocEdit{{Start: 0, End: 1, Delta: 2}, {Start: 0, End: 1, Delta: 3}, {Start: 0, End: 1, Delta: 4}}
	// An entry that the three edits moved from 10 to 19.
	const at = 19
	entry := func() state.Entry {
		return state.NewEntry(at, state.CtxResult{Ok: true, End: 21, From: 19, Examined: 22, Far: 21})
	}
	e := entry()
	p := statetest.NewBudgetParser(runtime.Limits{Compute: 1 << 40})
	interruptAt(p.Control, 3) // a poll within three units would observe the cancellation
	// Replaying edits on an entry is no event: it counts nothing and reaches no poll.
	if err := statetest.CatchFatal(t, func() { p.AdvanceEntry(e, at, edits) }); err != nil {
		t.Fatalf("replay under a canceled context = %v", err)
	}
	if p.Control.Used != 0 {
		t.Fatalf("edit replay counted %d units", p.Control.Used)
	}
	e = entry()
	p = statetest.NewBudgetParser(runtime.Limits{Compute: 3})
	want := entry()
	if !state.AdvanceEntry(want, at, edits) || !p.AdvanceEntry(e, at, edits) || !reflect.DeepEqual(state.EntryStored(e), state.EntryStored(want)) {
		t.Fatal("completed replay differs from ordinary edit replay")
	}
}

// The search for the old element after the edit and the scan of the elements after it are work of
// the Document, which charges nothing: a limit of one unit does not interrupt them, and the search finds
// the element that starts at the moved position.
func TestBudgetDocumentResyncSearchAndTailCountNothing(t *testing.T) {
	t.Parallel()
	elems := make([]state.RunElem, 513)
	for i := range elems {
		elems[i] = state.RunElem{Start: i * 2, From: 100}
	}
	for _, at := range []int{-1, 0, 1, 6, 510, 1024, 1025} {
		p := statetest.NewBudgetParser(runtime.Limits{Compute: 1})
		r := state.RunState{K: 3, J: -1, Max: -1, Shiftable: true, EditStart: -1, EditEnd: -1}
		r.SetOld(elems, nil)
		p.Pos = at
		got := p.RunResync(&r)
		if want := at >= 6 && at <= 1024 && at%2 == 0; got != want || got && r.J != at/2 {
			t.Fatalf("resync at %d = %v (j %d), want %v", at, got, r.J, want)
		}
		if p.Control.Used != 0 {
			t.Fatalf("resync at %d charged %d", at, p.Control.Used)
		}
	}
	// An element after the found one that examined input before the end of the edit stops the resync.
	p := statetest.NewBudgetParser(runtime.Limits{Compute: 1})
	r := state.RunState{J: -1, Max: -1, Shiftable: true, EditStart: 50, EditEnd: 101}
	r.SetOld(elems, nil)
	p.Pos = 400
	if p.RunResync(&r) || p.Control.Used != 0 {
		t.Fatalf("resynchronized over elements that examined the edit, charging %d", p.Control.Used)
	}
}

// Recording a run is work of the Document: it charges nothing, so no limit interrupts it.
func TestBudgetDocumentRunPublicationCountsNothing(t *testing.T) {
	t.Parallel()
	old := make([]state.RunElem, 128)
	mid := make([]state.RunElem, 1)
	for i := range old {
		old[i].Start = i
	}
	mid[0].Start = 900
	r := state.RunState{Key: state.RunKey{Site: 1}, K: 128, J: -1, Mid: state.RunBuilder{Last: mid}, Count: 129}
	r.SetOld(old, nil)
	p := statetest.NewBudgetParser(runtime.Limits{Compute: 1})
	p.Runs = map[state.RunKey]*state.RunRecord{r.Key: {Elems: old}}
	p.RunFinish(&r)
	if p.Control.Used != 0 || p.Runs[r.Key].Len() != 129 || state.RecordElems(p.Runs[r.Key])[128].Start != 900 {
		t.Fatalf("recording charged %d or differs", p.Control.Used)
	}
}

// TestBudgetDocumentShiftIsOneStep checks that placing a reused value under its shift is one step of
// the work of a Document, whatever the value holds: a canceled context that the first reservation
// observes stops it before it changes the entry, and one that the second observes lets it finish,
// visiting no node of the value. No Compute limit counts it.
func TestBudgetDocumentShiftIsOneStep(t *testing.T) {
	if !state.DocumentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	t.Parallel()
	child := nodes.Ptr(nodes.Data{Start: 2, End: 3})
	field := nodes.Ptr(nodes.Data{Start: 4, End: 5})
	kids := []*valueimpl.Node{child}
	for range 1000 {
		kids = append(kids, nodes.Ptr(nodes.Data{Start: 3, End: 3}))
	}
	root := nodes.Ptr(valueimpl.NewData(nil, 1, 6, 0).WithFields(valueimpl.Fields{{Name: "field", Value: field}}).WithElems(kids))
	p := statetest.NewBudgetParser(runtime.Limits{Compute: 1})
	interruptAt(p.Control, 1)
	e := state.NewEntry(1, state.CtxResult{Node: root, Ok: true, End: 1, From: 1, Examined: 1, Far: 1})
	if err := statetest.CatchFatal(t, func() { state.ShiftResult(p, e, 10) }); !errors.Is(err, context.Canceled) {
		t.Fatalf("shift interruption = %v", err)
	}
	if state.EntryStored(e).Node != root || state.EntryStored(e).Shift != 10 || nodes.D(root).Start != 1 || nodes.D(child).Start != 2 {
		t.Fatal("an interrupted shift changed the entry or a node")
	}
	p = statetest.NewBudgetParser(runtime.Limits{Compute: 1})
	interruptAt(p.Control, 2)
	if err := statetest.CatchFatal(t, func() { state.ShiftResult(p, e, 10) }); err != nil {
		t.Fatalf("a shift took more than one step: %v", err)
	}
	if p.Control.Used != 1 || p.Control.Doc != 1 || state.EntryStored(e).Node.Start() != 11 || nodes.D(root).Start != 1 || nodes.D(child).Start != 2 || nodes.D(field).Start != 4 {
		t.Fatalf("the shift counted %d units, %d of the Document, and reads at %d", p.Control.Used, p.Control.Doc, state.EntryStored(e).Node.Start())
	}
}

func TestBudgetDocumentRunAssemblyMatchesOrdinarySplice(t *testing.T) {
	for _, controlled := range []bool{false, true} {
		old := make([]state.RunElem, 8)
		for i := range old {
			old[i].Start = i
		}
		r := state.RunState{Key: state.RunKey{Site: 1}, K: 2, J: 4, T: 3, Mid: state.RunBuilder{Last: []state.RunElem{{Start: 900}}}, Post: state.RunBuilder{Last: []state.RunElem{{Start: 901}, {Start: 902}}}, Count: 8}
		r.SetOld(old, nil)
		p := &state.Parser{Runs: map[state.RunKey]*state.RunRecord{}}
		p.SetTuning(state.Tuning{MinRec: 1}) // Keep the splice fixture small, independent of the recording heuristic.
		if controlled {
			p.Control = state.NewBudgetControl(nil, runtime.Limits{Compute: 8})
		}
		p.RunFinish(&r)
		var got []int
		for _, el := range state.RecordElems(p.Runs[r.Key]) {
			got = append(got, el.Start)
		}
		if !reflect.DeepEqual(got, []int{0, 1, 900, 4, 5, 6, 901, 902}) {
			t.Fatalf("controlled=%v: %v", controlled, got)
		}
	}
}

func TestBudgetDocumentGrowthCopyReservation(t *testing.T) {
	t.Parallel()
	values := make([]*valueimpl.Node, 129)
	for i := range values {
		values[i] = nodes.Ptr(nodes.Data{Start: int32(i)})
	}
	before := append([]*valueimpl.Node(nil), values...)
	// Growing storage is no event: it counts nothing under a limit below the values it copies.
	p := statetest.NewBudgetParser(runtime.Limits{Compute: 128})
	if err := statetest.CatchFatal(t, func() { state.GrowSpend(p, values, 1) }); err != nil || p.Control.Used != 0 {
		t.Fatalf("growth = %v, counted %d units", err, p.Control.Used)
	}
	if !reflect.DeepEqual(values, before) {
		t.Fatal("growth changed source references")
	}
	p.Control = state.NewBudgetControl(nil, runtime.Limits{Compute: 129})
	got := state.GrowSpend(p, values, 1)
	if len(got) != 129 || cap(got) < 130 || !reflect.DeepEqual(got, values) {
		t.Fatal("growth did not preserve length and values")
	}
}

// TestBudgetDocumentShiftSharedEmptyGraph places a value that holds an empty node and a leaf twice,
// as an element and as a field, under a shift: each reads as one reference at its new position
// through both edges, no node changes, and a Clone taken before keeps what it held.
func TestBudgetDocumentShiftSharedEmptyGraph(t *testing.T) {
	if !state.DocumentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	t.Parallel()
	empty := nodes.Ptr(nodes.Data{Start: 0, End: 0})
	leaf := nodes.Ptr(nodes.Data{Start: 3, End: 4})
	root := nodes.Ptr(valueimpl.NewData(nil, 0, 0, 0).WithFields(valueimpl.Fields{{Name: "empty", Value: empty}, {Name: "leaf", Value: leaf}}).WithElems([]*valueimpl.Node{empty, leaf}))
	clone := value.NodeOf(root).Clone()
	history := codegentest.ResultJSON(clone, nil)
	p := statetest.NewBudgetParser(runtime.Limits{Compute: 32})
	e := state.NewEntry(1, state.CtxResult{Node: root, Ok: true, End: 1, From: 1, Examined: 1, Far: 1})
	state.ShiftResult(p, e, 2)
	// ref returns the reference that the edge i of the shifted value reaches: an element, or a field.
	ref := func(elem int, field string) (*valueimpl.Node, int32) {
		t, d := valueimpl.Follow(state.EntryStored(e).Node, 0)
		if field != "" {
			v, _ := nodes.FieldOf(state.EntryStored(e).Node, field)
			return valueimpl.Follow(v.(*valueimpl.Node), 0)
		}
		x, dx := nodes.D(t).Elem(elem)
		return valueimpl.Follow(x, d+dx)
	}
	for i, name := range []string{"empty", "leaf"} {
		et, ed := ref(i, "")
		ft, fd := ref(0, name)
		if et != ft || ed != fd || ed != 2 {
			t.Fatalf("%s: the element and the field reach (%p, %d) and (%p, %d), want one reference at distance 2", name, et, ed, ft, fd)
		}
	}
	if state.EntryStored(e).Node.Start() != 2 {
		t.Fatalf("the shifted value reads at %d, want 2", state.EntryStored(e).Node.Start())
	}
	if nodes.D(root).Start != 0 || nodes.D(empty).Start != 0 || nodes.D(leaf).Start != 3 || valuetest.At(nodes.D(root).Elem(0)) != empty {
		t.Fatal("the shift changed a node")
	}
	if codegentest.ResultJSON(clone, nil) != history {
		t.Fatal("the shift changed a Clone taken before")
	}
}

func TestBudgetDocumentStaleMemoCallReplayIsBounded(t *testing.T) {
	t.Parallel()
	p := &state.Parser{Memo: state.NewMemoTable(), Pos: 19, Gen: 3, Edits: []state.DocEdit{{Start: 0, End: 1, Delta: 2}, {Start: 0, End: 1, Delta: 3}, {Start: 0, End: 1, Delta: 4}}}
	r := &state.Rule{ID: 1}
	key := state.MemoKey{Rule: 1, Pos: 19}
	// The edits moved the entry from 10 to 19, where it stands.
	before := state.MemoStored{Key: key, CtxResult: state.CtxResult{Ok: true, End: 21, From: 19, Examined: 22, Far: 21}}
	p.Memo.Store(before)
	// The replay of the three edits is no event, and the call composition counts the call before
	// CallBegin (CallCharge), so the hit counts nothing here and reaches no poll.
	p.Control = state.NewBudgetControl(nil, runtime.Limits{Compute: 1 << 40})
	interruptAt(p.Control, 3)
	advanced := func() bool {
		e, found := p.Memo.Load(key)
		return found && e.Applied == 3 && e.Shift == 0
	}
	var ok, hit bool
	if err := statetest.CatchFatal(t, func() { _, ok, hit = p.CallBegin(r, 0, &state.CallState{}) }); err != nil || p.Control.Used != 0 {
		t.Fatalf("stale hit under a canceled context = %v, counted %d units", err, p.Control.Used)
	}
	if !ok || !hit || p.Pos != 21 || !advanced() {
		t.Fatalf("stale hit: ok=%v hit=%v pos=%d", ok, hit, p.Pos)
	}
	p.Memo.Store(before)
	p.Pos = 19
	p.Control = state.NewBudgetControl(nil, runtime.Limits{Compute: 1})
	_, ok, hit = p.CallBegin(r, 0, &state.CallState{})
	if !ok || !hit || p.Pos != 21 || !advanced() {
		t.Fatalf("completed stale hit: ok=%v hit=%v pos=%d", ok, hit, p.Pos)
	}
}

func TestBudgetDocumentGrowthRejectsNegativeCapacity(t *testing.T) {
	t.Parallel()
	panicOf := func(run func()) (got any) { defer func() { got = recover() }(); run(); return nil }
	values := []int{1}
	want := panicOf(func() { _ = slices.Grow(values, -1) })
	for _, p := range []*state.Parser{{}, statetest.NewBudgetParser(runtime.Limits{Compute: 1})} {
		got := panicOf(func() { state.GrowSpend(p, values, -1) })
		if got == nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("negative capacity panic=%v, want=%v", got, want)
		}
		if p.Control != nil && p.Control.Used != 0 {
			t.Fatal("invalid growth consumed spend")
		}
	}
}
