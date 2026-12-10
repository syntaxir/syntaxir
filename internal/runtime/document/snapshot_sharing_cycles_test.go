//go:build !sxir_snapshot_sharing_reference

package document_test

import (
	"runtime"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/testing/valuetest"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func TestSnapshotSharingCyclesAndTypedNil(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = "a"`)
	d, err := prog.NewDocument("main", "a")
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := d.Parse()
	if err != nil {
		t.Fatal(err)
	}
	stored := nodes.Stored(legacy)
	// A node holds one payload: the text goes before the node is made its own element.
	nodes.D(stored).SetText("")
	nodes.D(stored).SetElems([]*valueimpl.Node{stored, nil})
	nodes.D(stored).SetFields(valueimpl.Fields{{Name: "self", Value: stored}, {Name: "typedNil", Value: (*valueimpl.Node)(nil)}, {Name: "int", Value: 7}, {Name: "text", Value: "a"}})
	first, err := d.SnapshotWith(ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := d.SnapshotWith(ParseOptions{})
	if err != nil {
		t.Fatal("shared cycle", err)
	}
	if second.Root().Child(0) != second.Root() {
		t.Fatal("cycle identity")
	}
	if v, ok := second.Root().Field("typedNil"); !ok || v != (SnapshotNode{}) {
		t.Fatal("typed nil")
	}
	materialized := nodes.Stored(second.Materialize())
	if valuetest.At(nodes.D(materialized).Elem(0)) != materialized || nodes.D(materialized).Fields()[0].Value != materialized {
		t.Fatal("materialized cycle")
	}
	nodes.D(stored).Fields()[3].Value = "changed"
	if first.Root().Fields()[3].Value != "a" || second.Root().Fields()[3].Value != "a" {
		t.Fatal("legacy mutation reached snapshots")
	}
	runtime.KeepAlive(first)
}
