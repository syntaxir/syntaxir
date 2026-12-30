package state

import (
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestMissingSeedBytesFollowTheRecords holds the memory count of the insertions of seeds to the
// records that the parse keeps: recording a seed adds its insertions, recording it again replaces
// them, and giving its result back takes them off. The records of a parse end with it.
func TestMissingSeedBytesFollowTheRecords(t *testing.T) {
	t.Parallel()
	p := &Parser{Memo: NewMemoTable()}
	p.StartMissing(8)
	insert := func(pos int) {
		p.InsertMissing(MissingTokenEvent{Site: MissingTokenSite{ID: 1, Pos: pos}, Err: &value.SyntaxError{Pos: pos}})
	}
	seed := p.result(false)
	base := p.heldBytes()
	insert(0)
	p.RecordMissingSeed(seed, 0)
	one := p.heldBytes()
	if one <= base {
		t.Fatalf("a seed's insertions count nothing: %d bytes before, %d after", base, one)
	}
	insert(1)
	p.RecordMissingSeed(seed, 0)
	if got, want := p.Missing.seedBytes, seedEventsBytes(p.MissingSeedEvents(seed)); got != want {
		t.Fatalf("a seed recorded again counts %d bytes of insertions, want those of its last record, %d", got, want)
	}
	before := p.heldBytes()
	p.grown = seed
	p.releaseGrown(false)
	if p.Missing.seedBytes != 0 || len(p.Missing.Seeds) != 0 || p.heldBytes() >= before {
		t.Fatalf("a seed given back still counts: %d bytes of insertions, %d records, %d bytes held of %d", p.Missing.seedBytes, len(p.Missing.Seeds), p.heldBytes(), before)
	}
	p.RecordMissingSeed(p.result(false), 0)
	p.StartMissing(8)
	if p.Missing.seedBytes != 0 || len(p.Missing.Seeds) != 0 {
		t.Fatalf("a parse starts with %d seeds and %d bytes", len(p.Missing.Seeds), p.Missing.seedBytes)
	}
}
