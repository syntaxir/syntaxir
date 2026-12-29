package state

import (
	"strings"
	"testing"
	"unsafe"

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

// TestReaderAnchorAtPrunedPosition checks the position before a commit point that prunes the memo,
// which the floor keeps: an anchor recorded there before the prune keeps the memo entries and the
// first evaluations at it, and answers the memo lookups and the first calls there after, through a
// later anchor at it too; a first anchor recorded there after the prune, which holds neither, ends
// the parse with the error of invalid bytecode, before a memo lookup or a first call could read it.
func TestReaderAnchorAtPrunedPosition(t *testing.T) {
	commit := func(anchor bool) *Parser {
		p := readerWatermarkParser(4096, input.Bytes, 0)
		p.Memo.StartFirstCalls(2, false)
		p.Pos = 2047
		if anchor {
			p.Anchor(2047, 1)
		}
		p.MemoPut(MemoKey{Rule: 1, Pos: 2047}, p.Memo.Alloc())
		if !p.firstCall(2047, 1) {
			t.Fatal("the first call of rule 1 at 2047 is not first")
		}
		p.Pos = 2048
		p.MarkCommitPoint()
		if p.Memo.Base != 2048 || p.Floor != 2047 {
			t.Fatalf("memo base %d and floor %d after a commit point at 2048, want 2048 and 2047", p.Memo.Base, p.Floor)
		}
		p.Pos = 2047
		return p
	}

	p := commit(true)
	p.Anchor(2047, 1) // a later choice at the same position
	if _, found := p.MemoGet(MemoKey{Rule: 1, Pos: 2047}); !found {
		t.Error("the entry at the anchor that held 2047 at the prune is gone")
	}
	if p.firstCall(2047, 1) {
		t.Error("the second call of rule 1 at 2047 is first: the anchor lost the first evaluation")
	}
	if !p.firstCall(2047, 0) {
		t.Error("the first call of rule 0 at 2047 is not first")
	}

	for _, read := range []struct {
		name string
		f    func(p *Parser)
	}{
		{"memo lookup", func(p *Parser) { p.MemoGet(MemoKey{Rule: 1, Pos: 2047}) }},
		{"first call", func(p *Parser) { p.firstCall(2047, 1) }},
	} {
		p := commit(false)
		err := floorPanic(func() {
			p.Anchor(2047, 1)
			read.f(p)
		})
		if err == nil || !strings.Contains(err.Error(), "invalid bytecode") {
			t.Errorf("%s at a first anchor recorded at 2047 after the prune: %v, want the error of invalid bytecode", read.name, err)
		}
	}
}

// TestReaderAnchorsCounted checks the memory count of the held anchors: the stack at the most anchors
// held at once, the units that an anchor copies when the watermark passes it, at the size of their
// element type, and the words of the first evaluations that it takes at a prune; a released anchor
// takes what it kept off the count, and the stack stays at its most.
func TestReaderAnchorsCounted(t *testing.T) {
	stack := uint64(unsafe.Sizeof(Anchor{}))
	for _, c := range []struct {
		unit input.PositionUnit
		size uint64
	}{{input.Bytes, 1}, {input.CodePoints, 4}} {
		p := readerWatermarkParser(4096, c.unit, 0)
		p.Memo.StartFirstCalls(2, false)
		if got := p.anchorsHeldBytes(); got != stack {
			t.Fatalf("%s: the top anchor counts %d, want %d", c.unit, got, stack)
		}
		p.Pos = 10
		n := p.Anchor(10, 4) // a choice's anchor, keeping 4 units
		p.firstCall(10, 1)
		p.Pos = 2048
		p.MarkCommitPoint()
		if got, want := p.anchorsHeldBytes(), 2*stack+4*c.size+8; got != want {
			t.Errorf("%s: anchors after a commit point past one that keeps 4 units and a first call count %d, want %d", c.unit, got, want)
		}
		p.Unanchor(n)
		if got, want := p.anchorsHeldBytes(), 2*stack; got != want {
			t.Errorf("%s: anchors after the release count %d, want %d", c.unit, got, want)
		}
	}
}

// TestReaderFirstCallBelowCommitPoint checks a first call below the commit point before the prune,
// while the record of first calls still holds the position: at a held anchor the record answers, and
// at a position that no anchor keeps the call ends the parse with the error of invalid bytecode,
// whether or not the runtime has dropped the record there.
func TestReaderFirstCallBelowCommitPoint(t *testing.T) {
	p := readerWatermarkParser(4096, input.Bytes, 0)
	p.Memo.StartFirstCalls(2, false)
	p.Pos = 10
	p.Anchor(10, 0)
	p.Pos = 500
	p.MarkCommitPoint()
	if p.Memo.Base > 10 || p.CommitPoint != 500 {
		t.Fatalf("memo base %d and commit point %d after a commit point at 500, want no prune", p.Memo.Base, p.CommitPoint)
	}
	if !p.firstCall(10, 1) || p.firstCall(10, 1) {
		t.Error("the first and second calls of rule 1 at the anchor at 10 are not first and second")
	}
	err := floorPanic(func() { p.firstCall(12, 1) })
	if err == nil || !strings.Contains(err.Error(), "invalid bytecode") {
		t.Errorf("a first call at 12, which no anchor keeps: %v, want the error of invalid bytecode", err)
	}
}
