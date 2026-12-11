package state_test

import (
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// A parse counts the side records it takes: one for each node that gets fields beside a payload,
// none for a node whose fields are its payload, and none for a later change of the fields of a
// node that has one.
func TestSideRecordsCounted(t *testing.T) {
	p := &state.Parser{}
	text := valueimpl.NewString(valueimpl.MatchKind, 0, 2, "ab", 0)
	text.AttachFields([]string{"x"}, []*valueimpl.Node{{}}, make(valueimpl.Fields, 0, 1), p)
	if p.SideRecords != 1 || text.NumFields() != 1 || text.Text() != "ab" {
		t.Fatalf("a string node with a capture: %d side records, %d fields, text %q", p.SideRecords, text.NumFields(), text.Text())
	}
	st := valueimpl.NewData(valueimpl.KindOf("T", ""), 0, 0, 0).WithFields(make(valueimpl.Fields, 0, 2))
	st.AttachFields([]string{"y"}, []*valueimpl.Node{{}}, nil, p)
	if p.SideRecords != 1 || st.NumFields() != 1 {
		t.Fatalf("a struct with a capture: %d side records, %d fields", p.SideRecords, st.NumFields())
	}
}

// A parse counts the boxes of non-nil values it builds, and the field lists that a field write or
// the attachment of captures reallocates; a write into a list with room, the list a node without
// fields takes, and a box of nil count nothing.
func TestNodeStorageCounted(t *testing.T) {
	prog := &state.SharedProgram{}
	state.InitSharedProgram(prog, &program.Program{})
	p := &state.Parser{Prog: prog}
	p.NewBox(nil, 0, 0)
	p.NewBox(42, 0, 0)
	if p.BoxCells != 1 {
		t.Fatalf("a box of nil and a box of 42: %d box cells, want 1", p.BoxCells)
	}

	k := valueimpl.KindOf("T", "")
	full := p.NewNode(valueimpl.NewData(k, 0, 0, valueimpl.FlagFresh).WithFields(valueimpl.Fields{{Name: "a", Value: 1}}))
	p.SetValueField(full, "a", 2)
	if p.FieldGrowth != 0 {
		t.Fatalf("overwriting a held field: %d field growths, want 0", p.FieldGrowth)
	}
	mem := p.MemUsed
	p.SetValueField(full, "b", 3)
	if p.FieldGrowth != 1 || p.MemUsed-mem != grownPairs(1) || p.FieldMemory != grownPairs(1) {
		t.Fatalf("adding a field to a full list: %d field growths, %d bytes, %d field bytes; want 1, %d and %d", p.FieldGrowth, p.MemUsed-mem, p.FieldMemory, grownPairs(1), grownPairs(1))
	}

	scope := &program.Scope{Names: []string{"c", "d"}}
	capture := p.NewNode(valueimpl.NewData(valueimpl.MatchKind, 0, 0, 0))
	frame := &state.Frame{Vals: []*valueimpl.Node{capture, capture}}
	tight := p.NewNode(valueimpl.NewData(k, 0, 0, valueimpl.FlagFresh).WithFields(valueimpl.Fields{{Name: "a", Value: 1}}))
	p.AttachCaptures(tight, scope, frame, 0, 0)
	// Go's append grows a list of one to two, and then two to four: two reallocations, each new
	// list counted in Memory by its capacity.
	if want := grownPairs(1) + grownPairs(1) + grownPairs(2); p.FieldGrowth != 3 || nodes.D(tight).NumFields() != 3 || p.FieldMemory != want {
		t.Fatalf("attaching two captures to a full list of one: %d field bytes, want %d", p.FieldMemory, want)
	}
	if p.FieldGrowth != 3 || nodes.D(tight).NumFields() != 3 {
		t.Fatalf("attaching two captures to a full list of one: %d field growths, %d fields; want 3 and 3", p.FieldGrowth, nodes.D(tight).NumFields())
	}
	bare := p.NewNode(valueimpl.NewData(k, 0, 0, valueimpl.FlagFresh))
	p.AttachCaptures(bare, scope, frame, 0, 0)
	if want := grownPairs(1) + grownPairs(1) + grownPairs(2); p.FieldGrowth != 3 || nodes.D(bare).NumFields() != 2 || p.FieldMemory != want {
		t.Fatalf("attaching captures to a node without fields: %d field growths, %d fields; want 3 and 2", p.FieldGrowth, nodes.D(bare).NumFields())
	}
}

// A parse counts a struct held as values only that a write converts to pairs, and the list of pairs
// in Memory by its size: room for the values it held and one more. Writes that follow the layout
// convert nothing and count nothing, and neither does the attachment of captures to a struct that
// holds pairs already.
func TestValuesConversionCounted(t *testing.T) {
	prog := &state.SharedProgram{}
	state.InitSharedProgram(prog, &program.Program{})
	p := &state.Parser{Prog: prog}
	pair := uint64(unsafe.Sizeof(valueimpl.NodeField{}))
	k := valueimpl.KindOf("T", "").WithLayout([]string{"A", "B"})

	st := p.NewStruct(k, 2)
	mem := p.MemUsed
	p.SetValueField(st, "A", 1)
	p.SetValueField(st, "B", 2)
	p.SetValueField(st, "A", 3)
	if p.ValuesConverted != 0 || p.MemUsed != mem || len(nodes.D(st).Kind().Layout()) != 2 {
		t.Fatalf("writes in the layout: %d conversions, %d bytes, layout %q", p.ValuesConverted, p.MemUsed-mem, nodes.D(st).Kind().Layout())
	}
	p.SetValueField(st, "C", 4)
	if p.ValuesConverted != 1 || p.MemUsed-mem != 3*pair || p.FieldGrowth != 0 || nodes.D(st).NumFields() != 3 {
		t.Fatalf("a write off the layout of a struct of two values: %d conversions, %d bytes, %d growths, %d fields; want 1, %d, 0 and 3",
			p.ValuesConverted, p.MemUsed-mem, p.FieldGrowth, nodes.D(st).NumFields(), 3*pair)
	}
	mem = p.MemUsed
	p.SetValueField(st, "D", 5)
	if p.ValuesConverted != 1 || p.MemUsed-mem != grownPairs(3) || p.FieldGrowth != 1 {
		t.Fatalf("a write to the pairs of a converted struct: %d conversions, %d bytes, %d growths; want 1, %d and 1", p.ValuesConverted, p.MemUsed-mem, p.FieldGrowth, grownPairs(3))
	}

	scope := &program.Scope{Names: []string{"c"}}
	frame := &state.Frame{Vals: []*valueimpl.Node{p.NewNode(valueimpl.NewData(valueimpl.MatchKind, 0, 0, 0))}}
	captured := p.NewStruct(k, 2)
	p.SetValueField(captured, "A", 1)
	nodes.D(captured).SetFresh(true) // the rule's own node, which takes its captures in place
	mem = p.MemUsed
	if v := p.AttachCaptures(captured, scope, frame, 0, 0); v != captured {
		t.Fatal("the captures went to a wrapper")
	}
	if p.ValuesConverted != 2 || p.MemUsed-mem != 2*pair || nodes.D(captured).NumFields() != 2 {
		t.Fatalf("captures attached to a struct of one value: %d conversions, %d bytes, %d fields; want 2, %d and 2", p.ValuesConverted, p.MemUsed-mem, nodes.D(captured).NumFields(), 2*pair)
	}
	mem = p.MemUsed
	p.AttachCaptures(captured, scope, frame, 0, 0)
	if p.ValuesConverted != 2 || p.MemUsed != mem {
		t.Fatalf("captures attached again: %d conversions, %d bytes; want 2 and 0", p.ValuesConverted, p.MemUsed-mem)
	}

	// A struct built with room for one value grows its values to take the second name of its
	// layout, and the new list counts in Memory by its capacity.
	short := p.NewStruct(k, 1)
	p.SetValueField(short, "A", 1)
	mem, growth, fieldMem := p.MemUsed, p.FieldGrowth, p.FieldMemory
	p.SetValueField(short, "B", 2)
	if p.FieldGrowth-growth != 1 || p.MemUsed-mem != grownValues(1) || p.FieldMemory-fieldMem != grownValues(1) {
		t.Fatalf("a second value in room for one: %d growths, %d bytes, %d field bytes; want 1, %d and %d", p.FieldGrowth-growth, p.MemUsed-mem, p.FieldMemory-fieldMem, grownValues(1), grownValues(1))
	}
}

// grownPairs is the bytes of the list of pairs that Go's append makes from a full list of n: its
// capacity times the size of a pair, which a parse counts in Memory for a list that grew.
func grownPairs(n int) uint64 {
	return uint64(cap(append(make([]valueimpl.NodeField, n), valueimpl.NodeField{}))) * uint64(unsafe.Sizeof(valueimpl.NodeField{}))
}

// grownValues is grownPairs for a list of values.
func grownValues(n int) uint64 {
	return uint64(cap(append(make([]any, n), nil))) * uint64(unsafe.Sizeof(any(nil)))
}
