package state

import "testing"

// The note of a memo entry whose evaluation read the seed of a growth (MemoEntry.readSeed), wherever the
// entry is copied to another memo, joined with another entry of its key or answers a call: a reuse of
// its result counts as the read, by which a Document decides which runs it records (Parser.readSeedIn).

// noted returns an entry that notes a read of a seed if read, computed in a lookahead if silent.
func noted(read, silent bool) *MemoEntry {
	e := &MemoEntry{Ok: true, End: 1, Examined: 1, silent: silent}
	e.setReadSeed(read)
	return e
}

// TestAdoptKeepsReadSeed checks that the entry that a memo adopts from another one notes the read that
// the entry notes.
func TestAdoptKeepsReadSeed(t *testing.T) {
	for _, read := range []bool{false, true} {
		if got := NewMemoTable().adopt(noted(read, false)).readSeed(); got != read {
			t.Errorf("the adopted entry notes %v, want %v", got, read)
		}
	}
}

// TestStoreJoinsReadSeed checks that the entry that a store keeps under a key notes a read if the
// evaluation of the entry stored before or that of the call read a seed, whichever of the two entries
// it keeps, and that an entry that lags behind an edit it did not survive leaves no note.
func TestStoreJoinsReadSeed(t *testing.T) {
	r := &Rule{}
	r.ID, r.Memo = 1, true
	k := MemoKey{Rule: 1}
	// end ends the call of r at 0, whose evaluation read a seed if read, in a lookahead if silent.
	end := func(p *Parser, read, silent bool) {
		if silent {
			p.Silent = 1
		}
		p.Pos, p.Hw = 1, 1
		st := &CallState{exp: p.Isolate(0)}
		p.readSeed = read
		p.CallEnd(r, st, nil, true)
		p.Silent = 0
	}
	for _, silent := range []bool{false, true} { // whether the store keeps the entry stored before
		for _, reads := range [][2]bool{{false, false}, {false, true}, {true, false}, {true, true}} {
			p := &Parser{Memo: NewMemoTable(), MemoAll: true}
			before := p.MemoPut(k, noted(reads[0], false))
			end(p, reads[1], silent)
			e, found := p.MemoGet(k)
			if !found || (e == before) != silent {
				t.Fatalf("silent %v: the store kept the entry before: %v, want %v", silent, e == before, silent)
			}
			if got, want := e.readSeed(), reads[0] || reads[1]; got != want {
				t.Errorf("silent %v, reads %v: the entry notes %v, want %v", silent, reads, got, want)
			}
		}
	}

	p := &Parser{Memo: NewMemoTable(), MemoAll: true}
	p.MemoPut(k, noted(true, false))
	p.Edits = []DocEdit{{Start: 0, End: 1, Delta: 1}}
	p.Gen = 1
	end(p, false, false)
	if e, found := p.MemoGet(k); !found || e.readSeed() {
		t.Errorf("found %v: the store took the note of an entry that no lookup finds", found)
	}
}

// TestDeferredAnswerCountsReadSeed checks that a deferred call that takes its result from the strict memo
// counts the read that the entry notes, as the evaluation that it replaces would.
func TestDeferredAnswerCountsReadSeed(t *testing.T) {
	for _, read := range []bool{false, true} {
		s, p := strictReader(0)
		s.MemoPut(MemoKey{Rule: 1}, noted(read, false))
		if _, ok, hit := p.DeferredAnswer(sharedRule(1), 0); !ok || !hit {
			t.Fatalf("the call was not answered: %v, %v", ok, hit)
		}
		if p.readSeed != read || (p.SeedReads != 0) != read {
			t.Errorf("an entry with the note %v: the call noted %v and counted %d reads", read, p.readSeed, p.SeedReads)
		}
	}
}
