package state_test

import (
	"testing"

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
	if p.SideRecords != 1 || len(text.Fields()) != 1 || text.Text() != "ab" {
		t.Fatalf("a string node with a capture: %d side records, %d fields, text %q", p.SideRecords, len(text.Fields()), text.Text())
	}
	st := valueimpl.NewData(valueimpl.KindOf("T", ""), 0, 0, 0).WithFields(make(valueimpl.Fields, 0, 2))
	st.AttachFields([]string{"y"}, []*valueimpl.Node{{}}, nil, p)
	if p.SideRecords != 1 || len(st.Fields()) != 1 {
		t.Fatalf("a struct with a capture: %d side records, %d fields", p.SideRecords, len(st.Fields()))
	}
}
