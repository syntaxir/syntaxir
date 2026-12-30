package libgo

import (
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// A parse counts the side records it takes, as the parser state does: one for each node that gets
// fields beside a payload, none for a node whose fields are its payload.
func TestSideRecordsCounted(t *testing.T) {
	p := &Parser{}
	text := valueimpl.NewString(valueimpl.MatchKind, 0, 2, "ab", 0)
	text.AttachFields([]string{"x"}, []*valueimpl.Node{{}}, make(valueimpl.Fields, 0, 1), p)
	if p.sideRecords != 1 || text.NumFields() != 1 || text.Text() != "ab" {
		t.Fatalf("a string node with a capture: %d side records, %d fields, text %q", p.sideRecords, text.NumFields(), text.Text())
	}
	st := valueimpl.NewData(valueimpl.KindOf("T", ""), 0, 0, 0).WithFields(make(valueimpl.Fields, 0, 2))
	st.AttachFields([]string{"y"}, []*valueimpl.Node{{}}, nil, p)
	if p.sideRecords != 1 || st.NumFields() != 1 {
		t.Fatalf("a struct with a capture: %d side records, %d fields", p.sideRecords, st.NumFields())
	}
}

// A parse counts the boxes of non-nil values it builds, and the field lists that a field write or
// the attachment of captures reallocates, as the parser state does; a write into a list with room,
// the list a node without fields takes, and a box of nil count nothing.
func TestNodeStorageCounted(t *testing.T) {
	p := &Parser{}
	p.NewBox(nil, 0, 0)
	p.NewBox(42, 0, 0)
	if p.boxCells != 1 {
		t.Fatalf("a box of nil and a box of 42: %d box cells, want 1", p.boxCells)
	}

	k := valueimpl.KindOf("T", "")
	full := p.NewNode(valueimpl.NewData(k, 0, 0, valueimpl.FlagFresh).WithFields(valueimpl.Fields{{Name: "a", Value: 1}}))
	p.setValueField(full, "a", 2)
	if p.fieldGrowth != 0 {
		t.Fatalf("overwriting a held field: %d field growths, want 0", p.fieldGrowth)
	}
	mem := p.memUsed
	p.setValueField(full, "b", 3)
	if p.fieldGrowth != 1 || p.memUsed-mem != grownPairs(1) || p.fieldMemory != grownPairs(1) {
		t.Fatalf("adding a field to a full list: %d field growths, %d bytes, %d field bytes; want 1, %d and %d", p.fieldGrowth, p.memUsed-mem, p.fieldMemory, grownPairs(1), grownPairs(1))
	}

	names := []string{"c", "d"}
	capture := p.NewNode(valueimpl.NewData(valueimpl.MatchKind, 0, 0, 0))
	frame := &CaptureFrame{Vals: []*valueimpl.Node{capture, capture}}
	tight := p.NewNode(valueimpl.NewData(valueimpl.SeqKind, 0, 0, 0).WithFields(valueimpl.Fields{{Name: "a", Value: 1}}))
	p.AttachCaptures(tight, names, frame, 0, 0, false)
	// Go's append grows a list of one to two, and then two to four: two reallocations, each new
	// list counted in Memory by its capacity.
	if want := grownPairs(1) + grownPairs(1) + grownPairs(2); p.fieldGrowth != 3 || D(tight).NumFields() != 3 || p.fieldMemory != want {
		t.Fatalf("attaching two captures to a full list of one: %d field bytes, want %d", p.fieldMemory, want)
	}
	if p.fieldGrowth != 3 || D(tight).NumFields() != 3 {
		t.Fatalf("attaching two captures to a full list of one: %d field growths, %d fields; want 3 and 3", p.fieldGrowth, D(tight).NumFields())
	}
	bare := p.NewNode(valueimpl.NewData(valueimpl.SeqKind, 0, 0, 0))
	p.AttachCaptures(bare, names, frame, 0, 0, false)
	if want := grownPairs(1) + grownPairs(1) + grownPairs(2); p.fieldGrowth != 3 || D(bare).NumFields() != 2 || p.fieldMemory != want {
		t.Fatalf("attaching captures to a node without fields: %d field growths, %d fields; want 3 and 2", p.fieldGrowth, D(bare).NumFields())
	}
}

// A parse counts a struct held as values only that a write converts to pairs, and the list of pairs
// in memory by its size, as the parser state does: room for the values it held and one more. Writes
// that follow the layout convert nothing and count nothing, and neither does the attachment of
// captures to a struct that holds pairs already.
func TestValuesConversionCounted(t *testing.T) {
	p := &Parser{}
	pair := uint64(unsafe.Sizeof(valueimpl.NodeField{}))
	k := valueimpl.KindOf("T", "").WithLayout([]string{"A", "B"})
	newStruct := func() *valueimpl.Node {
		return p.NewNode(valueimpl.NewData(k, 0, 0, 0).WithValues(p.values(2)))
	}

	st := newStruct()
	mem := p.memUsed
	p.setValueField(st, "A", 1)
	p.setValueField(st, "B", 2)
	p.setValueField(st, "A", 3)
	if p.valuesConverted != 0 || p.memUsed != mem || len(D(st).Kind().Layout()) != 2 {
		t.Fatalf("writes in the layout: %d conversions, %d bytes, layout %q", p.valuesConverted, p.memUsed-mem, D(st).Kind().Layout())
	}
	p.setValueField(st, "C", 4)
	if p.valuesConverted != 1 || p.memUsed-mem != 3*pair || p.fieldGrowth != 0 || D(st).NumFields() != 3 {
		t.Fatalf("a write off the layout of a struct of two values: %d conversions, %d bytes, %d growths, %d fields; want 1, %d, 0 and 3",
			p.valuesConverted, p.memUsed-mem, p.fieldGrowth, D(st).NumFields(), 3*pair)
	}
	mem = p.memUsed
	p.setValueField(st, "D", 5)
	if p.valuesConverted != 1 || p.memUsed-mem != grownPairs(3) || p.fieldGrowth != 1 {
		t.Fatalf("a write to the pairs of a converted struct: %d conversions, %d bytes, %d growths; want 1, %d and 1", p.valuesConverted, p.memUsed-mem, p.fieldGrowth, grownPairs(3))
	}

	names := []string{"c"}
	frame := &CaptureFrame{Vals: []*valueimpl.Node{p.NewNode(valueimpl.NewData(valueimpl.MatchKind, 0, 0, 0))}}
	captured := newStruct()
	p.setValueField(captured, "A", 1)
	mem = p.memUsed
	// AttachCaptures gives fields to tuples alone, so the struct takes them as the representation does.
	p.countFieldWrites(D(captured).AttachFields(names, frame.Vals, nil, p))
	if p.valuesConverted != 2 || p.memUsed-mem != 2*pair || D(captured).NumFields() != 2 {
		t.Fatalf("captures attached to a struct of one value: %d conversions, %d bytes, %d fields; want 2, %d and 2", p.valuesConverted, p.memUsed-mem, D(captured).NumFields(), 2*pair)
	}
	mem = p.memUsed
	p.countFieldWrites(D(captured).AttachFields(names, frame.Vals, nil, p))
	if p.valuesConverted != 2 || p.memUsed != mem {
		t.Fatalf("captures attached again: %d conversions, %d bytes; want 2 and 0", p.valuesConverted, p.memUsed-mem)
	}

	// A struct built with room for one value grows its values to take the second name of its
	// layout, and the new list counts in Memory by its capacity.
	short := p.NewNode(valueimpl.NewData(k, 0, 0, 0).WithValues(p.values(1)))
	p.setValueField(short, "A", 1)
	mem, growth, fieldMem := p.memUsed, p.fieldGrowth, p.fieldMemory
	p.setValueField(short, "B", 2)
	if p.fieldGrowth-growth != 1 || p.memUsed-mem != grownValues(1) || p.fieldMemory-fieldMem != grownValues(1) {
		t.Fatalf("a second value in room for one: %d growths, %d bytes, %d field bytes; want 1, %d and %d", p.fieldGrowth-growth, p.memUsed-mem, p.fieldMemory-fieldMem, grownValues(1), grownValues(1))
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
