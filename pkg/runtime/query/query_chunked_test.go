package query

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestStructuralQueryChunkedLists checks that a query over a tree whose lists are chunked finds
// the matches of the same tree with flat lists, at the same paths, and charges the same: the
// smallest compute limit that lets it finish is the same.
func TestStructuralQueryChunkedLists(t *testing.T) {
	tree := func(chunked bool) *valueimpl.Node {
		elems := []*valueimpl.Node{nil}
		for i := range 300 {
			elems = append(elems, nodes.Ptr(valueimpl.NewString(valueimpl.KindOf(valueimpl.TypeString, "identifier"), 0, 0, fmt.Sprint(i), valueimpl.FlagTerminal)))
		}
		list := nodes.Ptr(valueimpl.NewData(valueimpl.ListValueKind, 0, 0, 0))
		if chunked {
			nodes.D(list).SetChunked(valueimpl.NewChunked(elems))
		} else {
			nodes.D(list).SetElems(elems)
		}
		return nodes.Ptr(valueimpl.NewData(valueimpl.KindOf("File", ""), 0, 0, 0).WithFields(valueimpl.Fields{{Name: "items", Value: list}}))
	}
	type found struct {
		Text string
		Path []Edge
	}
	run := func(q *Query, root *valueimpl.Node, opts ...Option) ([]found, error) {
		ms, err := q.Matches(value.NodeOf(root), opts...)
		var out []found
		for _, m := range ms {
			for _, c := range m.Captures {
				text := ""
				if n, ok := c.Value.(*valueimpl.Node); ok {
					text = n.Text()
				}
				out = append(out, found{text, c.Path})
			}
		}
		return out, err
	}
	for _, p := range []Pattern{
		{Rule: "identifier", Capture: "name"},
		{Type: "File", Fields: []FieldPattern{{Name: "items", Pattern: Pattern{Category: "list", Capture: "items"}}}},
	} {
		q, err := Compile(p, nil)
		if err != nil {
			t.Fatal(err)
		}
		flat, chunked := tree(false), tree(true)
		want, err := run(q, flat)
		if err != nil || len(want) == 0 {
			t.Fatalf("%+v on flat lists: %v, %v", p, want, err)
		}
		got, err := run(q, chunked)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%+v on chunked lists: %v, %v; want %v", p, got, err, want)
		}
		least := func(root *valueimpl.Node) uint64 {
			for limit := uint64(1); ; limit++ {
				if _, err := q.Matches(value.NodeOf(root), WithLimits(runtime.Limits{Compute: limit})); !errors.Is(err, runtime.ErrLimit) {
					return limit
				}
			}
		}
		if a, b := least(flat), least(chunked); a != b {
			t.Fatalf("%+v: the least limit is %d on chunked lists, %d on flat ones", p, b, a)
		}
	}
}
