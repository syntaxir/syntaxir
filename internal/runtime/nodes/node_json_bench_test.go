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
				data, err := value.NodeOf(workload.root, nil).MarshalJSON()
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
		children[i] = Ptr(Data{
			Kind:  valueimpl.KindOf("Token", "item"),
			Start: int32(i * 3),
			End:   int32(i*3 + 2),
			Text:  "item<&>",
		})
	}
	return Ptr(Data{
		Kind:  valueimpl.KindOf("Record", "entry"),
		Start: 0,
		End:   24,
		Fields: valueimpl.Fields{
			{Name: "name", Value: "example"},
			{Name: "count", Value: int64(len(children))},
			{Name: "items", Value: []any{"one", int32(2), true}},
		},
	}.WithElems(children))
}

func benchmarkDeepJSONNode(depth int) *valueimpl.Node {
	root := Ptr(Data{Kind: valueimpl.KindOf("Tree", "branch")})
	node := root
	for i := 1; i < depth; i++ {
		child := Ptr(Data{Kind: valueimpl.KindOf("Tree", "branch"), Start: int32(i), End: int32(i + 1)})
		D(node).SetElems([]*valueimpl.Node{child})
		node = child
	}
	D(node).Kind = valueimpl.KindOf("Token", "leaf")
	D(node).Text = "end"
	return root
}
