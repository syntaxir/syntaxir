package nodes

import (
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

var benchmarkNodeJSONBytes []byte

func BenchmarkNodeJSON(b *testing.B) {
	for _, workload := range []struct {
		name string
		root *valueimpl.Node
	}{
		{name: "shallow", root: benchmarkShallowJSONNode()},
		{name: "deep", root: benchmarkDeepJSONNode(512)},
	} {
		b.Run(workload.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				data, err := value.NodeOf(workload.root).MarshalJSON()
				if err != nil {
					b.Fatal(err)
				}
				benchmarkNodeJSONBytes = data
			}
		})
	}
}

func benchmarkShallowJSONNode() *valueimpl.Node {
	children := make([]*valueimpl.Node, 8)
	for i := range children {
		children[i] = Ptr(valueimpl.NewString(valueimpl.KindOf("Token", "item"), int32(i*3), int32(i*3+2), "item<&>", 0))
	}
	return Ptr(valueimpl.NewData(valueimpl.KindOf("Record", "entry"), 0, 24, 0).WithFields(valueimpl.Fields{
		{Name: "name", Value: "example"},
		{Name: "count", Value: int64(len(children))},
		{Name: "items", Value: []any{"one", int32(2), true}},
	}).WithElems(children))
}

func benchmarkDeepJSONNode(depth int) *valueimpl.Node {
	root := Ptr(valueimpl.NewData(valueimpl.KindOf("Tree", "branch"), 0, 0, 0))
	node := root
	for i := 1; i < depth; i++ {
		child := Ptr(valueimpl.NewData(valueimpl.KindOf("Tree", "branch"), int32(i), int32(i+1), 0))
		D(node).SetElems([]*valueimpl.Node{child})
		node = child
	}
	D(node).SetKind(valueimpl.KindOf("Token", "leaf"))
	D(node).SetText("end")
	return root
}
