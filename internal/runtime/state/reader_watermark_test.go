package state

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// readerWatermarkParser returns a reader parse of n units of "a" with its input read and its commit
// points begun (BeginCommits), with the mutant mut of the watermark (Tuning.CommitMut).
func readerWatermarkParser(n int, unit input.PositionUnit, mut int) *Parser {
	p := &Parser{Prog: &SharedProgram{}, Memo: NewMemoTable(), MaxDepth: DefaultMaxDepth}
	p.SetReaderInput(strings.NewReader(strings.Repeat("a", n)), unit, nil, 0)
	p.SetTuning(Tuning{CommitMut: mut})
	p.Fill(n)
	p.BeginCommits()
	return p
}

// floorPanic runs f and returns the error of invalid bytecode that it ends the parse with, or nil.
func floorPanic(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			fe, ok := r.(Fatal)
			if !ok {
				panic(r)
			}
			err = fe.Err
		}
	}()
	f()
	return nil
}

// TestReaderAnchorKeepsMemo checks that a commit point that prunes the memo past an anchor keeps the
// memo entries at the anchor's position, which answer a later call there, and that the entries at a
// position that no anchor keeps go: a lookup there ends the parse with the error of invalid bytecode.
// With the mutant that drops the entries at the anchors' positions (CommitDropAnchorMemo), the later
// call finds nothing.
func TestReaderAnchorKeepsMemo(t *testing.T) {
	for _, unit := range []input.PositionUnit{input.Bytes, input.CodePoints} {
		for _, mut := range []int{0, CommitDropAnchorMemo} {
			p := readerWatermarkParser(4096, unit, mut)
			p.Pos = 10
			p.Anchor(10, 4) // a choice's anchor, keeping 4 units
			p.MemoPut(MemoKey{Rule: 1, Pos: 10}, MemoStored{})
			p.MemoPut(MemoKey{Rule: 1, Pos: 11}, MemoStored{})
			p.Pos = 2048
			p.MarkCommitPoint()
			if p.Memo.base <= 11 || p.Floor != 2047 {
				t.Fatalf("%s mutant %d: memo base %d and floor %d after a commit point at 2048", unit, mut, p.Memo.base, p.Floor)
			}
			_, found := p.MemoGet(MemoKey{Rule: 1, Pos: 10})
			if want := mut == 0; found != want {
				t.Errorf("%s mutant %d: the entry at the anchor found %v, want %v", unit, mut, found, want)
			}
			if _, found := p.MemoGet(MemoKey{Rule: 2, Pos: 10}); found {
				t.Errorf("%s mutant %d: the anchor answers a rule that stored nothing there", unit, mut)
			}
			err := floorPanic(func() { p.MemoGet(MemoKey{Rule: 1, Pos: 11}) })
			if err == nil || !strings.Contains(err.Error(), "invalid bytecode") {
				t.Errorf("%s mutant %d: a lookup at 11, which no anchor keeps: %v, want the error of invalid bytecode", unit, mut, err)
			}
		}
	}
}

// TestReaderAnchorStoresMemo checks that a call at an anchor's position below the commit point stores
// its memo entry in the anchor, which answers the next call there, and that a store at a position
// that no anchor keeps ends the parse with the error of invalid bytecode.
func TestReaderAnchorStoresMemo(t *testing.T) {
	p := readerWatermarkParser(4096, input.Bytes, 0)
	p.Pos = 10
	p.Anchor(10, 4)
	p.Pos = 2048
	p.MarkCommitPoint()
	key := MemoKey{Rule: 3, Pos: 10}
	for _, end := range []int{12, 14} { // the second store replaces the entry of the first
		e := p.Memo.newEntry(10, nil, true, end, false, 0)
		if kept := p.memoPut(key, e); kept != e {
			t.Fatalf("the store at the anchor kept %+v, not the stored entry %+v", kept, e)
		}
		if got := p.memoGet(key); got != e || got.end() != end {
			t.Errorf("the lookup at the anchor found %+v, want the stored entry %+v", got, e)
		}
	}
	err := floorPanic(func() { p.MemoPut(MemoKey{Rule: 3, Pos: 12}, MemoStored{}) })
	if err == nil || !strings.Contains(err.Error(), "invalid bytecode") {
		t.Errorf("a store at 12, which no anchor keeps: %v, want the error of invalid bytecode", err)
	}
}
