package libgo

import "testing"

// TestTretypeAllocatesNoExtensionWithoutFields checks that converting a list node to another node type copies
// it without allocating the extension of the node (seqExt) when the node has no record fields, and that a
// copy of a record allocates its fields: the control that shows the measure can fail.
func TestTretypeAllocatesNoExtensionWithoutFields(t *testing.T) {
	p := &TParser{}
	plain := &TSeq{Typ: "list"}
	record := &TSeq{Typ: "tuple", x: &seqExt{fields: []tfield{{}}}}
	// The copy's node comes from a chunk, so an allocation is shared by many calls and AllocsPerRun rounds it down.
	if n := testing.AllocsPerRun(256, func() { p.tretype(plain, 1) }); n >= 1 {
		t.Fatalf("a copy without fields allocates %v times per call, want none beyond the node chunk", n)
	}
	if n := testing.AllocsPerRun(256, func() { p.tretype(record, 1) }); n < 1 {
		t.Fatalf("a copy of a record allocates %v times per call, want its fields allocated", n)
	}
}
