//go:build !sxir_budget_controls_reference

package state

import (
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// streamUnderLimit returns the parser of a stream that delivers its elements, with a control that
// counts its memory.
func streamUnderLimit() (*Parser, *BudgetControl) {
	p := &Parser{Memo: NewMemoTable(), Emit: func(*valueimpl.Node) error { return nil }}
	p.SetTuning(Tuning{})
	c := &BudgetControl{Limits: runtime.Limits{Memory: 1 << 30}}
	p.Control = c
	c.AttachMemory(p)
	return p, c
}

// TestStreamKeepsPrefixValues checks that the memory count keeps the texts, strings and environments
// that the start rule built before its #stream repetition, which are counted apart from the chunks
// (spec/runtime/streaming.md#memory): through the commits of the pass, which still return those of
// the elements, and, when the checkpoint holds a value of the prefix, through the recovery pass that
// follows. The text snapshot of the prefix is counted once.
func TestStreamKeepsPrefixValues(t *testing.T) {
	if !StreamPrefixIsolation {
		t.Skip("the reference build does not separate the prefix")
	}
	const prefix, element = 5000, 640
	p, c := streamUnderLimit()
	p.StreamText = StreamTextSnapshot{Source: "prefix"}
	c.values = prefix
	before := c.MemoryUsed()
	p.StartStreamChunks()
	if used := c.MemoryUsed(); used != before {
		t.Errorf("the start of the repetition changes the count from %d to %d", before, used)
	}
	for i := range 2 {
		c.values += element
		p.splitChunks()
		c.releaseRetired(1)
		if p.MemKept != prefix || c.values != 0 || c.pending != 0 {
			t.Errorf("commit %d leaves %d bytes of the prefix, %d of values and %d pending, want %d, 0 and 0", i+1, p.MemKept, c.values, c.pending, prefix)
		}
	}

	p.ckMode = checkpointRecord
	p.ck = &StreamCheckpoint{pos: 10, count: 1, items: []checkpointItem{{v: &valueimpl.Node{}, end: 4}}}
	if ck := p.TakeCheckpoint(c); ck == nil {
		t.Fatal("the pass leaves no checkpoint")
	}
	c.ReleasePass()
	q := &Parser{Memo: NewMemoTable()}
	c.AttachMemory(q)
	if used := c.MemoryUsed(); used < prefix {
		t.Errorf("the recovery pass starts at a count of %d, less than the %d of the prefix", used, prefix)
	}
}

// TestStreamSharesPendingValues checks that the values that a commit of a stream let go of, but that a
// memo entry may hold, stay counted in the recovery pass when it takes an entry with a value.
func TestStreamSharesPendingValues(t *testing.T) {
	const element = 640
	for _, valued := range []bool{false, true} {
		p, c := streamUnderLimit()
		c.noteStored(20) // by a lookahead past the end of the element
		e := &MemoEntry{Ok: true, End: 21}
		if valued {
			e.Node = &valueimpl.Node{}
		}
		p.Memo.Put(MemoKey{Pos: 20}, e)
		c.values = element
		p.splitChunks()
		if c.pending != element {
			t.Fatalf("the commit leaves %d bytes pending, want %d", c.pending, element)
		}
		if p.TakeStrictEntries(c, func(int32) bool { return true }).table.Len() != 1 {
			t.Fatal("the entry is not taken")
		}
		c.ReleasePass()
		if held := c.sharedValues; valued != (held >= element) {
			t.Errorf("entry with a value %v: %d bytes of values stay counted, of %d pending", valued, held, element)
		}
	}
}
