package state

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The tests of this file pin the edges of the rule that a lookup applies through the index of the edit
// log (AdvanceEntry): which edits it counts before an entry (edit.left), where an edit after the entry
// starts to replace input that the entry examined (edit.next), which edits it counts as its own, and the
// entries at an edit's positions, which the edit decides at once instead (Splice).

// advanced reports whether AdvanceEntry keeps the entry e, found at pos after the edits eds, and returns
// it as AdvanceEntry left it.
func advanced(e MemoEntry, pos int, eds ...DocEdit) (MemoEntry, bool) {
	ok := AdvanceEntry(&e, editLogOf(eds...), pos)
	return e, ok
}

// An entry that depends on positions is dropped by an edit before it that changed the length of the
// text, and kept by one that did not; an entry that holds recovered errors, whose lines and columns any
// edit before it may change, is dropped by both; an entry that does neither moves.
func TestAdvanceEntryLeftOfTheEntry(t *testing.T) {
	t.Parallel()
	entry := func(pos int, pinned, errs bool) MemoEntry {
		e := docEntry(MemoEntry{Ok: true, End: int32(pos + 2), From: int32(pos), Examined: uint32(pos + 3), Far: int32(pos + 2), Positional: pinned}, 0, 0)
		if errs {
			e.SetRecs(nil, ErrEntry(&value.SyntaxError{}))
		}
		return e
	}
	for _, c := range []struct {
		name    string
		at, pos int // the entry's position before and after the edit
		ed      DocEdit
	}{
		// The insertion at 10 decides the entry at 10 at once; the one at 11 is the first that a lookup
		// meets after it, at 12.
		{"one after an insertion", 11, 12, DocEdit{Start: 10, End: 10, Delta: 1}},
		// The deletion of [10, 13) decides the entries at 10 to 13; the one at 14 is the first after it,
		// at 11.
		{"one after a deletion", 14, 11, DocEdit{Start: 10, End: 13, Delta: -3}},
		{"far after a replacement", 40, 42, DocEdit{Start: 10, End: 12, Delta: 2}},
	} {
		for _, kind := range []struct {
			name         string
			pinned, errs bool
		}{{"movable", false, false}, {"pinned", true, false}, {"with errors", false, true}} {
			e, ok := advanced(entry(c.at, kind.pinned, kind.errs), c.pos, c.ed)
			movable := !kind.pinned && !kind.errs
			if ok != movable {
				t.Errorf("%s, %s: kept %v, want %v", c.name, kind.name, ok, movable)
			}
			if ok && (int(e.From) != c.pos || int(e.Examined) != c.pos+3 || int(e.End) != c.pos+2 || e.shift() != int32(c.pos-c.at)) {
				t.Errorf("%s, %s: moved to from %d, examined %d, end %d, shift %d; want %d, %d, %d, %d", c.name, kind.name, e.From, e.Examined, e.End, e.shift(), c.pos, c.pos+3, c.pos+2, c.pos-c.at)
			}
			// An edit before it that keeps the length of the text keeps every kind but the one with errors,
			// unmoved.
			same := DocEdit{Start: c.ed.Start - 2, End: c.ed.Start - 1}
			e, ok = advanced(entry(c.at, kind.pinned, kind.errs), c.at, same)
			if ok != !kind.errs || ok && (int(e.From) != c.at || e.shift() != 0) {
				t.Errorf("%s, %s: an edit before it of the same length: kept %v at %d, shift %d; want kept %v", c.name, kind.name, ok, e.From, e.shift(), !kind.errs)
			}
		}
	}
}

// An edit after the entry that starts at the end of the input that the entry examined keeps it; one that
// starts a unit before that end replaced input it examined. The examined end counts from the position
// that the earlier edits moved the entry to, and from the unit before it when the entry examined that
// unit.
func TestAdvanceEntryNextAfterTheEntry(t *testing.T) {
	t.Parallel()
	for _, before := range []bool{false, true} {
		// The entry at 10 examined up to 15, and the unit 9 if before. Each case takes a new entry, as
		// the edits it accounts for are kept outside the struct.
		entry := func() MemoEntry {
			e := docEntry(MemoEntry{Ok: true, End: 12, From: 10, Examined: 15, Far: 12}, 0, 0)
			if before {
				e.From = 9
				e.setBefore(1)
			}
			return e
		}
		// An insertion at 2 moves the entry to 13 and its examined end to 18.
		ins := DocEdit{Start: 2, End: 2, Delta: 3}
		for _, c := range []struct {
			start int
			kept  bool
		}{{18, true}, {17, false}, {25, true}} {
			ed := DocEdit{Start: c.start, End: c.start + 1, Delta: 4}
			got, ok := advanced(entry(), 13, ins, ed)
			if ok != c.kept {
				t.Errorf("before %v: an edit at %d after the entry: kept %v, want %v", before, c.start, ok, c.kept)
			}
			if ok && (got.Examined != 18 || got.End != 15 || got.shift() != 3) {
				t.Errorf("before %v: an edit at %d: examined %d, end %d, shift %d; want 18, 15, 3", before, c.start, got.Examined, got.End, got.shift())
			}
		}
	}
}

// The edits that an entry accounts for are not applied again: an edit of a gen at most the entry's
// counts neither before it nor after it, and the edit after them does.
func TestAdvanceEntryCountsTheEditsAfterItsGen(t *testing.T) {
	t.Parallel()
	// The pinned entry at 10 examined up to 15 and accounts for the first edit, an insertion before it
	// and a replacement inside its examined input, which it was stored after.
	eds := []DocEdit{{Start: 2, End: 2, Delta: 1}, {Start: 12, End: 13, Delta: 0}}
	pinned := docEntry(MemoEntry{Ok: true, End: 12, From: 10, Examined: 15, Far: 12, Positional: true}, 2, 0)
	if _, ok := advanced(pinned, 10, eds...); !ok {
		t.Error("an entry that accounts for both edits is dropped")
	}
	// The edit after them, an insertion before it, drops the pinned entry.
	if _, ok := advanced(pinned, 11, append(eds, DocEdit{Start: 0, End: 0, Delta: 1})...); ok {
		t.Error("a pinned entry is kept by an insertion before it that it does not account for")
	}
	// An entry that accounts only for the insertion is dropped by the replacement inside its input.
	inside := docEntry(MemoEntry{Ok: true, End: 12, From: 10, Examined: 15, Far: 12}, 1, 0)
	if _, ok := advanced(inside, 10, eds...); ok {
		t.Error("an entry is kept by a replacement inside its examined input")
	}
	// One that accounts for neither moves by the insertion and is dropped by the replacement, which the
	// insertion moved.
	if _, ok := advanced(docEntry(MemoEntry{Ok: true, End: 11, From: 9, Examined: 14, Far: 11}, 0, 0), 10, eds...); ok {
		t.Error("an entry is kept by a replacement inside its examined input, after an insertion before it")
	}
}

// An insertion at the position of an entry, whose start and end are the same, is decided at once by the
// edit (Splice): an entry that examined only input from there on moves with the input, and a pinned one
// goes; an entry that examined the unit before goes too.
func TestSpliceDecidesInsertionsAtTheEntry(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		entry  MemoEntry
		kept   bool
		at, to int
	}{
		{"movable", MemoEntry{Ok: true, End: 7, From: 5, Examined: 8, Far: 7}, true, 5, 7},
		{"pinned", MemoEntry{Ok: true, End: 7, From: 5, Examined: 8, Far: 7, Positional: true}, false, 5, 7},
		{"examined the unit before", MemoEntry{Ok: true, End: 7, From: 4, Examined: 8, Far: 7}, false, 5, 7},
	} {
		tb := NewMemoTable()
		e := tb.Alloc()
		*e = docEntry(c.entry, 0, 0)
		if c.entry.From < 5 {
			e.setBefore(1)
		}
		tb.Put(MemoKey{Rule: 1, Pos: c.at}, e)
		log := EditMemo(tb, nil, DocEdit{Start: 5, End: 5, Delta: 2})
		got, found := tb.Get(MemoKey{Rule: 1, Pos: c.to})
		if found != c.kept {
			t.Errorf("%s: found at %d %v, want %v", c.name, c.to, found, c.kept)
			continue
		}
		if found && (got.Vgen() != uint32(log.Len()) || got.From != 7 || got.Examined != 10) {
			t.Errorf("%s: the edit left vgen %d, from %d, examined %d; want %d, 7, 10", c.name, got.Vgen(), got.From, got.Examined, log.Len())
		}
	}
}

// An insertion at the position of an entry that examined nothing, and moves with the input, keeps the
// entry there and a copy of it after the inserted input, where the entries that examined input from the
// position move: a parse from scratch evaluates the call at both ends of the inserted input, the second
// within the calls that moved. The copy has records of its own, so that retiring either leaves the
// other whole. A pinned entry, one with recovered errors, and an entry at a replacement that is no
// insertion are not copied.
func TestSpliceCopiesEmptyEntriesAtInsertions(t *testing.T) {
	t.Parallel()
	exps := []ExpID{3, 4}
	for _, c := range []struct {
		name   string
		entry  MemoEntry
		errs   bool
		ed     DocEdit
		copied bool
	}{
		{"movable", MemoEntry{Ok: true, End: 5, From: 5, Examined: 5, Far: 5}, false, DocEdit{Start: 5, End: 5, Delta: 2}, true},
		{"failed", MemoEntry{End: 5, From: 5, Examined: 5, Far: 5}, false, DocEdit{Start: 5, End: 5, Delta: 2}, true},
		{"pinned", MemoEntry{Ok: true, End: 5, From: 5, Examined: 5, Far: 5, Positional: true}, false, DocEdit{Start: 5, End: 5, Delta: 2}, false},
		{"with errors", MemoEntry{Ok: true, End: 5, From: 5, Examined: 5, Far: 5}, true, DocEdit{Start: 5, End: 5, Delta: 2}, false},
		{"replacement", MemoEntry{Ok: true, End: 5, From: 5, Examined: 5, Far: 5}, false, DocEdit{Start: 5, End: 6, Delta: 1}, false},
	} {
		tb := NewMemoTable()
		e := tb.Alloc()
		*e = docEntry(c.entry, 0, 0)
		e.SetExps(tb, exps)
		if c.errs {
			e.SetRecs(nil, ErrEntry(&value.SyntaxError{}))
		}
		tb.Put(MemoKey{Rule: 1, Pos: 5}, e)
		// An edit far after the entry, which it does not account for when the insertion comes.
		log := EditMemo(tb, nil, DocEdit{Start: 40, End: 41, Delta: 0})
		log = EditMemo(tb, log, c.ed)
		at, found := tb.Get(MemoKey{Rule: 1, Pos: 5})
		if !found || at != e || at.From != 5 || at.Examined != 5 || at.shift() != 0 {
			t.Fatalf("%s: the entry at 5 is %v %+v, want the entry, unmoved", c.name, found, at)
		}
		to := 5 + c.ed.Delta
		cp, found := tb.Get(MemoKey{Rule: 1, Pos: to})
		if found != c.copied {
			t.Fatalf("%s: found at %d %v, want %v", c.name, to, found, c.copied)
		}
		if !found {
			continue
		}
		if cp == e || int(cp.From) != to || int(cp.Examined) != to || int(cp.End) != to || int(cp.Far) != to || int(cp.shift()) != c.ed.Delta ||
			cp.Vgen() != uint32(log.Len()) || cp.Ok != c.entry.Ok || !slices.Equal(cp.Exps(), exps) {
			t.Fatalf("%s: the copy at %d is %+v, shift %d, vgen %d, expectations %v", c.name, to, cp, cp.shift(), cp.Vgen(), cp.Exps())
		}
		tb.Retire(e)
		if !slices.Equal(cp.Exps(), exps) || int(cp.shift()) != c.ed.Delta {
			t.Fatalf("%s: retiring the entry changed its copy: expectations %v, shift %d", c.name, cp.Exps(), cp.shift())
		}
	}
}

// An edit that brings two entries to one position under one key joins them as a store does: the one
// computed outside a lookahead stays if only one of them is, and otherwise the first kept, and it takes
// the present sets of both, so that it answers every call that either answered. A deletion brings the
// entry at its end to its start; an insertion that copies an entry that examined nothing, followed by the
// deletion of the inserted input, brings the copy back onto the entry.
func TestSpliceJoinsEntriesOfOneKey(t *testing.T) {
	t.Parallel()
	entryAt := func(tb *MemoTable, pos int, silent bool, present uint32) *MemoEntry {
		e := tb.Alloc()
		*e = docEntry(MemoEntry{Ok: true, End: int32(pos), From: int32(pos), Examined: uint32(pos), Far: int32(pos)}, 0, 0)
		e.silent = silent
		e.setPresent(tb, present)
		tb.Put(MemoKey{Rule: 1, Pos: pos}, e)
		return e
	}
	only := func(tb *MemoTable) (at int, e *MemoEntry) {
		n := 0
		tb.EachAt(func(pos int, x *MemoEntry) { at, e, n = pos, x, n+1 })
		if n != 1 {
			t.Fatalf("the table holds %d entries, want one", n)
		}
		return at, e
	}
	for _, c := range []struct {
		name                 string
		silent5, silent8     bool
		wantSilent, wantFrom bool // wantFrom: the entry from 5 stays
	}{
		{"the one outside a lookahead stays", true, false, false, false},
		{"the one outside a lookahead stays, first", false, true, false, true},
		{"the first stays among equals", false, false, false, true},
		{"the first stays among silent ones", true, true, true, true},
	} {
		tb := NewMemoTable()
		e5, e8 := entryAt(tb, 5, c.silent5, 1), entryAt(tb, 8, c.silent8, 2)
		log := EditMemo(tb, nil, DocEdit{Start: 5, End: 8, Delta: -3})
		at, e := only(tb)
		want := e8
		if c.wantFrom {
			want = e5
		}
		if at != 5 || e != want || e.silent != c.wantSilent || e.Present() != 3 || e.Vgen() != uint32(log.Len()) {
			t.Fatalf("%s: the entry at %d is the one from 5 %v, silent %v, present %b, vgen %d", c.name, at, e == e5, e.silent, e.Present(), e.Vgen())
		}
		if got, found := tb.Get(MemoKey{Rule: 1, Pos: 5}); !found || got != e {
			t.Fatalf("%s: a lookup at 5 found %v", c.name, found)
		}
	}
	// An insertion copies the entry at its point after the inserted input; deleting the inserted input
	// brings the copy back onto the entry, and one of them stays.
	tb := NewMemoTable()
	entryAt(tb, 5, false, 1)
	log := EditMemo(tb, nil, DocEdit{Start: 5, End: 5, Delta: 2})
	if tb.Len() != 2 {
		t.Fatalf("after the insertion the table holds %d entries, want the entry and its copy", tb.Len())
	}
	log = EditMemo(tb, log, DocEdit{Start: 5, End: 7, Delta: -2})
	if at, e := only(tb); at != 5 || e.Present() != 1 || e.Vgen() != uint32(log.Len()) || e.shift() != 0 {
		t.Fatalf("after the round trip the entry is at %d, present %b, vgen %d, shift %d", at, e.Present(), e.Vgen(), e.shift())
	}
}

// A Document keeps at most maxVariants variants of a rule and binding level in a chain, however long the
// session: the store of a new variant into a full chain removes a dropped variant first, and otherwise the
// one stored or found the longest ago, the one nearest the end of the chain among equals.
func TestMemoPutCapsVariants(t *testing.T) {
	t.Parallel()
	p := &Parser{Input: Input{Control: NewBudgetControl(nil, runtime.Limits{Compute: 1 << 30})}, Memo: NewMemoTable(), MemoAll: true}
	const pos = 5
	store := func(v int, examined int) {
		e := p.Memo.Alloc()
		*e = docEntry(MemoEntry{Ok: true, End: pos + 1, From: pos, Examined: uint32(examined)}, p.Gen, 0)
		p.MemoPut(MemoKey{Rule: 1, Pos: pos, Env: []any{int64(v)}}, e)
	}
	variants := func() map[int64]bool {
		out := map[int64]bool{}
		p.Memo.EachAt(func(at int, e *MemoEntry) {
			if at == pos && e.Rule == 1 {
				out[e.EnvKey()[0].(int64)] = true
			}
		})
		return out
	}
	edit := func(ed DocEdit) {
		p.Edits = EditMemo(p.Memo, p.Edits, ed)
		p.Gen = uint32(p.Edits.Len())
	}
	// 40 variants stored without an edit between them: the chain keeps the last 32.
	for v := range 40 {
		store(v, pos+1)
	}
	got := variants()
	if len(got) != maxVariants || got[7] || !got[8] || !got[39] {
		t.Fatalf("after 40 stores: %d variants, 7 kept %v, 8 kept %v, 39 kept %v", len(got), got[7], got[8], got[39])
	}
	// An edit far after the chain keeps every variant; a lookup after it finds variant 8, which is then
	// seen the latest, so the next store removes variant 9, the one nearest the end among the others.
	edit(DocEdit{Start: 50, End: 51, Delta: 1})
	if _, found := p.MemoGet(MemoKey{Rule: 1, Pos: pos, Env: []any{int64(8)}}); !found {
		t.Fatal("variant 8 is not found after an edit after it")
	}
	store(40, pos+1)
	if got := variants(); len(got) != maxVariants || !got[8] || got[9] || !got[40] {
		t.Fatalf("after a lookup of variant 8 and a store: %d variants, 8 kept %v, 9 kept %v, 40 kept %v", len(got), got[8], got[9], got[40])
	}
	// A variant that examined the input up to 30, which the next edit replaces, is dropped: the store
	// after the edit removes it, not the variant seen the longest ago.
	store(41, 30)
	if got := variants(); len(got) != maxVariants || got[10] || !got[41] {
		t.Fatalf("after storing variant 41: %d variants, 10 kept %v, 41 kept %v", len(got), got[10], got[41])
	}
	edit(DocEdit{Start: 20, End: 21, Delta: 0})
	store(42, pos+1)
	if got := variants(); len(got) != maxVariants || got[41] || !got[11] || !got[42] {
		t.Fatalf("after an edit that drops variant 41 and a store: %d variants, 41 kept %v, 11 kept %v, 42 kept %v", len(got), got[41], got[11], got[42])
	}
}
