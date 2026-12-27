package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
)

// The reads of the strict memo by the recovery pass of a Document (spec/runtime/documents.md#recovery),
// on the tables themselves.

// strictReader returns the parser of a strict pass that stores in a strict memo, and the parser of a
// recovery pass of the same Document that reads it, under the mutant mut (Tuning.DocPassMut).
func strictReader(mut int) (strict, recovery *Parser) {
	strict = &Parser{Memo: NewMemoTable(), MemoAll: true}
	recovery = &Parser{Memo: NewMemoTable(), StrictMemo: strict.Memo, MemoAll: true, RecoveryPass: true}
	recovery.SetTuning(Tuning{DocPassMut: mut})
	return strict, recovery
}

// sharedRule returns a memoized pass-independent rule whose ID is id in both programs.
func sharedRule(id int) *Rule {
	r := &Rule{}
	r.ID, r.StrictID, r.Memo = id, id, true
	return r
}

// TestStrictReadComparesAtMostTheScan checks that a read of the strict memo compares at most memoScan
// entries of a position and then misses, without using or building the index of the position, which
// the mutant uses.
func TestStrictReadComparesAtMostTheScan(t *testing.T) {
	const rules = memoScan + 8
	for _, mut := range []int{0, DocPassStrictReadWrites} {
		s, p := strictReader(mut)
		for id := 1; id <= rules; id++ {
			s.MemoPut(MemoKey{Rule: id}, &MemoEntry{Ok: true, End: 1})
		}
		index, found := s.Memo.IndexBytes, 0
		for id := 1; id <= rules; id++ {
			if _, ok := p.MemoLookup(sharedRule(id), MemoKey{Rule: id}); ok {
				found++
			}
		}
		want := memoScan
		if mut != 0 {
			want = rules
		}
		if found != want {
			t.Errorf("mutant %d: %d of %d entries at one position found, want %d", mut, found, rules, want)
		}
		if mut == 0 && s.Memo.IndexBytes != index {
			t.Errorf("the reads changed the index of the position from %d to %d bytes", index, s.Memo.IndexBytes)
		}
	}
}

// TestStrictReadAfterRecoveryMemo checks that the recovery memo is looked up first, and that an entry
// of the key there, even one that does not answer the call, keeps the strict memo from being read: the
// call is then evaluated.
func TestStrictReadAfterRecoveryMemo(t *testing.T) {
	s, p := strictReader(0)
	k := MemoKey{Rule: 1}
	s.MemoPut(k, &MemoEntry{Ok: true, End: 1})
	own := p.MemoPut(k, &MemoEntry{silent: true})
	if e, found := p.MemoLookup(sharedRule(1), k); !found || e != own {
		t.Fatalf("the lookup returned %+v, %v; want the entry of the recovery memo %+v", e, found, own)
	}
	if _, _, hit := p.CallBegin(sharedRule(1), 0, &CallState{}); hit {
		t.Fatal("a call outside a lookahead was answered although the recovery memo holds only a result from inside one")
	}
}

// TestStrictReadsReturnOneValue checks that two reads of one strict entry that an edit shifted give one
// value for the comparison of growing results, which then compares no pair of nodes, and that the reads
// leave the strict entry as it was.
func TestStrictReadsReturnOneValue(t *testing.T) {
	s, p := strictReader(0)
	n := s.NewNode(nodes.Data{Start: 5, End: 6})
	stored := s.MemoPut(MemoKey{Rule: 1, Pos: 5}, &MemoEntry{Node: n, Ok: true, End: 6, From: 5, Examined: 6})
	p.Edits = EditMemo(s.Memo, nil, DocEdit{Delta: 2})
	p.Gen = uint32(len(p.Edits))
	var read [2]*MemoEntry
	for i := range read {
		e, found := p.MemoLookup(sharedRule(1), MemoKey{Rule: 1, Pos: 7})
		if !found || e.End != 8 || e.shift() != 2 {
			t.Fatalf("read %d: %+v, %v; want the entry with end 8 under a shift of 2", i, e, found)
		}
		p.shiftResult(e)
		read[i] = e
	}
	budget := 0
	if !p.nodesEqual(read[0].Node, read[1].Node, &budget) {
		t.Error("two reads of one strict entry gave two values")
	}
	if stored.Node != n || stored.End != 6 || stored.Vgen() != 0 || stored.Seen() != 0 || stored.shift() != 0 {
		t.Errorf("the reads changed the strict entry: %+v", stored)
	}
}
