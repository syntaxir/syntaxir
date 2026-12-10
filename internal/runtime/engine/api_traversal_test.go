package engine_test

import (
	"bytes"
	"errors"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func TestTraversalPublicFacade(t *testing.T) {
	parser, err := compileTestSource(`rule main = "é"`, "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
		node, err := parser.Parse("é", engine.WithUnit(unit))
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		callback := func(v value.WalkVisit) (value.WalkAction, error) {
			count++
			if v.Depth != 0 || v.Edge.Kind != value.WalkRoot || v.Node != node || v.Parent.IsValid() {
				t.Fatal(v)
			}
			return value.WalkContinue, nil
		}
		if err := value.Walk(node, callback); err != nil || count != 1 {
			t.Fatal(count, err)
		}
		count = 0
		if err := (value.Cursor{Root: node, Unit: unit}).At(0, callback); err != nil || count != 1 {
			t.Fatal(count, err)
		}
		var output bytes.Buffer
		if err := node.WriteJSON(&output); err != nil || output.Len() == 0 {
			t.Fatal(err)
		}
		// A node holds one payload: the text goes before the node is made its own element.
		nodes.SetNodeText(nodes.Stored(node), "")
		nodes.SetNodeElems(nodes.Stored(node), []*valueimpl.Node{nodes.Stored(node)})
		var cycle *value.CycleError
		if err := value.Walk(node, func(value.WalkVisit) (value.WalkAction, error) { return value.WalkContinue, nil }); !errors.As(err, &cycle) {
			t.Fatalf("cycle = %v", err)
		}
	}
}
