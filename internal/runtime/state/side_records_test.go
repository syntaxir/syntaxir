package state_test

import (
	"testing"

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
	p.SetValueField(full, "b", 3)
	if p.FieldGrowth != 1 {
		t.Fatalf("adding a field to a full list: %d field growths, want 1", p.FieldGrowth)
	}

	scope := &program.Scope{Names: []string{"c", "d"}}
	capture := p.NewNode(valueimpl.NewData(valueimpl.MatchKind, 0, 0, 0))
	frame := &state.Frame{Vals: []*valueimpl.Node{capture, capture}}
	tight := p.NewNode(valueimpl.NewData(k, 0, 0, valueimpl.FlagFresh).WithFields(valueimpl.Fields{{Name: "a", Value: 1}}))
	p.AttachCaptures(tight, scope, frame, 0, 0)
	// Go's append grows a list of one to two, and then two to four: two reallocations.
	if p.FieldGrowth != 3 || nodes.D(tight).NumFields() != 3 {
		t.Fatalf("attaching two captures to a full list of one: %d field growths, %d fields; want 3 and 3", p.FieldGrowth, nodes.D(tight).NumFields())
	}
	bare := p.NewNode(valueimpl.NewData(k, 0, 0, valueimpl.FlagFresh))
	p.AttachCaptures(bare, scope, frame, 0, 0)
	if p.FieldGrowth != 3 || nodes.D(bare).NumFields() != 2 {
		t.Fatalf("attaching captures to a node without fields: %d field growths, %d fields; want 3 and 2", p.FieldGrowth, nodes.D(bare).NumFields())
	}
}
