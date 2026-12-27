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
			p.MemoPut(MemoKey{Rule: 1, Pos: 10}, p.Memo.Alloc())
			p.MemoPut(MemoKey{Rule: 1, Pos: 11}, p.Memo.Alloc())
			p.Pos = 2048
			p.MarkCommitPoint()
			if p.Memo.Base <= 11 || p.Floor != 2047 {
				t.Fatalf("%s mutant %d: memo base %d and floor %d after a commit point at 2048", unit, mut, p.Memo.Base, p.Floor)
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

// TestReaderAnchorKeepsMark checks that the start-table bit at an anchor's position outlives the commit
// point that drops it from the table, whether the threshold entry was stored before the commit point or
// after it, that an anchor at a start without an entry is not marked, and that a lookup and a store at a
// position that no anchor keeps end the parse with the error of invalid bytecode. With the mutant that
// drops the bits at the anchors' positions (CommitDropAnchorMark), neither start is marked.
func TestReaderAnchorKeepsMark(t *testing.T) {
	for _, unit := range []input.PositionUnit{input.Bytes, input.CodePoints} {
		for _, mut := range []int{0, CommitDropAnchorMark} {
			p := readerWatermarkParser(4096, unit, mut)
			for _, pos := range []int{10, 20, 30} {
				p.Pos = pos
				p.Anchor(pos, 4)
			}
			p.thrMark(10)
			p.Pos = 3000 // past half of the window, so that it is dropped
			p.MarkCommitPoint()
			if p.starts.marked(10) {
				t.Fatalf("%s mutant %d: the table still holds position 10 after a commit point at 3000", unit, mut)
			}
			p.thrMark(20)
			for _, c := range []struct {
				pos  int
				want bool
			}{{10, mut == 0}, {20, mut == 0}, {30, false}} {
				if got := p.thrMarked(c.pos); got != c.want {
					t.Errorf("%s mutant %d: position %d marked %t, want %t", unit, mut, c.pos, got, c.want)
				}
			}
			for name, f := range map[string]func(){"lookup": func() { p.thrMarked(11) }, "store": func() { p.thrMark(11) }} {
				if err := floorPanic(f); err == nil || !strings.Contains(err.Error(), "invalid bytecode") {
					t.Errorf("%s mutant %d: a %s at 11, which no anchor keeps: %v, want the error of invalid bytecode", unit, mut, name, err)
				}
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
	e := p.Memo.Alloc()
	if kept := p.MemoPut(MemoKey{Rule: 3, Pos: 10}, e); kept != e {
		t.Fatalf("the store at the anchor kept %p, not the stored entry %p", kept, e)
	}
	if got, found := p.MemoGet(MemoKey{Rule: 3, Pos: 10}); !found || got != e {
		t.Errorf("the lookup at the anchor found %p (%v), want the stored entry %p", got, found, e)
	}
	err := floorPanic(func() { p.MemoPut(MemoKey{Rule: 3, Pos: 12}, p.Memo.Alloc()) })
	if err == nil || !strings.Contains(err.Error(), "invalid bytecode") {
		t.Errorf("a store at 12, which no anchor keeps: %v, want the error of invalid bytecode", err)
	}
}
