package state

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The reads of the strict memo by the recovery pass of a Document (spec/runtime/documents.md#recovery),
// on the tables themselves.

// strictReader returns the parser of a strict pass that stores in a strict memo, and the parser of a
// recovery pass of the same Document that reads it, under the mutant mut (Tuning.DocPassMut).
func strictReader(mut int) (strict, recovery *Parser) {
	strict = &Parser{Memo: NewDocumentMemo(), MemoAll: true}
	recovery = &Parser{Memo: NewDocumentMemo(), StrictMemo: strict.Memo, MemoAll: true, RecoveryPass: true}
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
// entries of a position and then misses, without using or building the index of the position. The
// mutant that only reads the index is caught, and so is the one that also writes to the entry.
func TestStrictReadComparesAtMostTheScan(t *testing.T) {
	const rules = memoScan + 8
	for _, mut := range []int{0, DocPassStrictIndex, DocPassStrictReadWrites} {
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

// TestStrictReadCountsDroppedEntries checks that a strict entry that an edit dropped counts among the
// entries that a read compares while it stays in the chain, and no longer once it lags or a later edit
// covers its position, while a store under its key makes it an answer again. The entry of rule 1 lies
// behind the others at its position, which examined the character that the first edit replaces.
func TestStrictReadCountsDroppedEntries(t *testing.T) {
	for _, dropped := range []int{memoScan - 1, memoScan} {
		for _, then := range []string{"lag", "edit", "store"} {
			s, p := strictReader(0)
			k := MemoKey{Rule: 1, Pos: 5}
			stored := s.MemoPut(k, &MemoEntry{Ok: true, End: 6, From: 5, Examined: 6})
			for id := 2; id <= dropped+1; id++ {
				s.MemoPut(MemoKey{Rule: id, Pos: 5}, &MemoEntry{Ok: true, End: 6, From: 5, Examined: 9})
			}
			edit := func(start int) {
				p.Edits = EditMemo(s.Memo, p.Edits, DocEdit{Start: start, End: start + 1})
				s.Edits, s.Gen, p.Gen = p.Edits, uint32(len(p.Edits)), uint32(len(p.Edits))
			}
			read := func(rule int) bool {
				_, found := p.MemoLookup(sharedRule(rule), MemoKey{Rule: rule, Pos: 5})
				return found
			}
			edit(8)
			if read(2) {
				t.Fatal("a read returned an entry that an edit dropped")
			}
			if found := read(1); found != (dropped < memoScan) {
				t.Errorf("behind %d dropped entries: found %v", dropped, found)
			}
			switch then {
			case "lag":
				// The strict pass finds the entry through the index, so it does not lag with the others.
				if e, found := s.MemoLookup(sharedRule(1), k); !found || e != stored || e.Vgen() != 1 {
					t.Fatalf("the strict pass found %+v, %v; want %+v with one edit applied", e, found, stored)
				}
				for len(p.Edits) <= PendingEditLimit {
					edit(20)
				}
			case "edit":
				edit(4) // covers the positions 4 and 5
			case "store":
				e := &MemoEntry{Ok: true, End: 6, From: 5, Examined: 6}
				e.setVgen(s.Memo, s.Gen)
				s.MemoPut(MemoKey{Rule: 2, Pos: 5}, e)
				if !read(2) {
					t.Errorf("behind %d dropped entries: the read missed the entry stored again", dropped-1)
				}
				continue
			}
			if !read(1) {
				t.Errorf("the read missed the entry after %s removed %d dropped entries", then, dropped)
			}
		}
	}
}

// ownTree returns a tree equal to n that shares no node with it. The elements of n are flat and it has
// no fields.
func ownTree(n *valueimpl.Node) *valueimpl.Node {
	d := *nodes.D(n)
	if elems, _ := d.Flat(); len(elems) > 0 {
		elems = slices.Clone(elems)
		for i, e := range elems {
			elems[i] = ownTree(e)
		}
		d = d.WithElems(elems)
	}
	return nodes.Ptr(d)
}

// TestStrictReadsShareGrownResults checks that the comparison of growing results takes one stored node
// at one distance as one value across the reads of the strict memo, whatever its size: the steps of a
// growth that hold a value of more than 64 nodes from two reads of an entry, or from the entries of two
// rules that share the node, get one identity. Reads that each give a value of their own do not.
func TestStrictReadsShareGrownResults(t *testing.T) {
	for _, own := range []bool{false, true} {
		s, p := strictReader(0)
		if own {
			p.SetTuning(Tuning{StrictRead: func(e *MemoEntry) { e.Node = ownTree(e.Node) }})
		}
		elems := make([]*valueimpl.Node, 100)
		for i := range elems {
			elems[i] = s.NewNode(valueimpl.NewString(valueimpl.MatchKind, int32(5+i), int32(6+i), "a", valueimpl.FlagTerminal))
		}
		big := s.NewNode(valueimpl.NewData(valueimpl.ListKind, 5, 105, 0).WithElems(elems))
		for id := 1; id <= 2; id++ {
			s.MemoPut(MemoKey{Rule: id, Pos: 5}, &MemoEntry{Node: big, Ok: true, End: 105, From: 5, Examined: 106})
		}
		p.Edits = EditMemo(s.Memo, nil, DocEdit{Delta: 2})
		p.Gen = uint32(len(p.Edits))
		var first *MemoEntry
		var id uint64
		for i, rule := range []int{1, 1, 2} {
			e, found := p.MemoLookup(sharedRule(rule), MemoKey{Rule: rule, Pos: 7})
			if !found {
				t.Fatalf("rule %d: no entry found", rule)
			}
			p.shiftResult(e)
			step := &MemoEntry{Ok: true, End: 107, From: 7, Examined: 108,
				Node: p.NewNode(valueimpl.NewData(valueimpl.ListKind, 7, 107, 0).WithElems([]*valueimpl.Node{e.Node}))}
			got, gotID := p.canonicalSeed(7, 0, growKey{rule: 9}, step)
			if i == 0 {
				first, id = got, gotID
				continue
			}
			if same := got == first && gotID == id; same == own {
				t.Errorf("a value of its own for each read %v: the step with the value of rule %d has the identity of the first: %v", own, rule, same)
			}
		}
	}
}
