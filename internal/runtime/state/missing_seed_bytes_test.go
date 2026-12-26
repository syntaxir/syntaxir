package state

import (
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestMissingSeedBytesFollowTheRecords holds the memory count of the insertions of seeds to the
// records that the memo table keeps: recording a seed adds its insertions, recording it again
// replaces them, and retiring its entry, or ending the parse of a Document, takes them off.
func TestMissingSeedBytesFollowTheRecords(t *testing.T) {
	t.Parallel()
	p := &Parser{Memo: NewMemoTable()}
	p.StartMissing(8)
	insert := func(pos int) {
		p.InsertMissing(MissingTokenEvent{Site: MissingTokenSite{ID: 1, Pos: pos}, Err: &value.SyntaxError{Pos: pos}})
	}
	base := p.heldBytes()
	seed := p.Memo.Alloc()
	insert(0)
	p.RecordMissingSeed(seed, 0)
	one := p.heldBytes()
	if one <= base {
		t.Fatalf("a seed's insertions count nothing: %d bytes before, %d after", base, one)
	}
	insert(1)
	p.RecordMissingSeed(seed, 0)
	if got, want := p.Memo.seedBytes, seedEventsBytes(p.MissingSeedEvents(seed)); got != want {
		t.Fatalf("a seed recorded again counts %d bytes of insertions, want those of its last record, %d", got, want)
	}
	before := p.heldBytes()
	p.Memo.Retire(seed)
	if p.Memo.seedBytes != 0 || len(p.Memo.seeds) != 0 || p.heldBytes() >= before {
		t.Fatalf("a retired seed still counts: %d bytes of insertions, %d records, %d bytes held of %d", p.Memo.seedBytes, len(p.Memo.seeds), p.heldBytes(), before)
	}
	other := p.Memo.Alloc()
	p.RecordMissingSeed(other, 0)
	p.Memo.DropMissingSeeds()
	if p.Memo.seedBytes != 0 || len(p.Memo.seeds) != 0 {
		t.Fatalf("the end of a parse leaves %d seeds and %d bytes", len(p.Memo.seeds), p.Memo.seedBytes)
	}
}
