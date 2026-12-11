package value

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// chunkedTree builds the same tree twice, with its lists flat and chunked: a tuple holding a list
// node of n leaves and a struct whose field holds a list value of n leaves and nil, with a leaf
// shared between the two lists and a field that leads back to the root.
func chunkedTree(n int, chunked bool) Node {
	leaf := func(i int) *valueimpl.Node {
		return stored(valueimpl.Data[valueimpl.Node]{Kind: valueimpl.KindOf("Leaf", "leaf"), Start: int32(i), End: int32(i + 1), Text: fmt.Sprint(i), Terminal: true})
	}
	shared := leaf(-1)
	list := func(kind *valueimpl.Kind, withNil bool) *valueimpl.Node {
		elems := []*valueimpl.Node{shared}
		for i := range n {
			elems = append(elems, leaf(i))
		}
		if withNil {
			elems = append(elems, nil)
		}
		l := stored(valueimpl.Data[valueimpl.Node]{Kind: kind, Start: 0, End: int32(n)})
		if chunked {
			l.D().SetChunked(valueimpl.NewChunked(elems))
		} else {
			l.D().SetElems(elems)
		}
		return l
	}
	items := list(valueimpl.KindOf(valueimpl.TypeList, "items"), false)
	s := stored(valueimpl.Data[valueimpl.Node]{Kind: valueimpl.KindOf("S", ""), Start: 0, End: int32(n)})
	root := stored(valueimpl.Data[valueimpl.Node]{Kind: valueimpl.KindOf(valueimpl.TypeTuple, "file"), Start: 0, End: int32(n)})
	root.D().SetElems([]*valueimpl.Node{items, s})
	s.D().Fields = valueimpl.Fields{{Name: "xs", Value: list(valueimpl.ListValueKind, true)}, {Name: "n", Value: n}}
	return NodeOf(root, nil)
}

// stored returns a new stored node with the representation d.
func stored(d valueimpl.Data[valueimpl.Node]) *valueimpl.Node {
	n := new(valueimpl.Node)
	*n.D() = d
	return n
}

// walkTrace prints the visits of Walk without the identity of the nodes.
func walkTrace(t *testing.T, root Node) string {
	t.Helper()
	var b strings.Builder
	err := Walk(root, func(v WalkVisit) (WalkAction, error) {
		typ, n := "nil", 0
		if v.Node.IsValid() {
			typ, n = v.Node.Type(), v.Node.Len()
		}
		fmt.Fprintf(&b, "%d %d/%d/%s %s %d|", v.Depth, v.Edge.Kind, v.Edge.ChildIndex, v.Edge.FieldName, typ, n)
		return WalkContinue, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestChunkedListReadsAsFlat checks that a tree whose lists are chunked reads as the same tree with
// flat lists: Len, Elem and Elems, String, MarshalJSON, Walk, and Clone, whose copy keeps the form
// of each list and reads the same again.
func TestChunkedListReadsAsFlat(t *testing.T) {
	for _, n := range []int{0, 5, 100, 1500} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			flat, chunked := chunkedTree(n, false), chunkedTree(n, true)
			fl, cl := flat.Elem(0), chunked.Elem(0)
			if n > 0 && cl.p.D().Chunked() == nil {
				t.Fatal("the list is not chunked")
			}
			if fl.Len() != cl.Len() {
				t.Fatalf("Len %d, want %d", cl.Len(), fl.Len())
			}
			for i, e := range cl.Elems() {
				if e.Text() != fl.Elem(i).Text() || cl.Elem(i) != e {
					t.Fatalf("element %d differs", i)
				}
			}
			if cl.Elem(0) != chunked.Elem(1).Field("xs").Elem(0) {
				t.Fatal("the shared leaf is not shared")
			}
			want := []string{flat.String(), mustJSON(t, flat), walkTrace(t, flat)}
			clone := chunked.Clone()
			if n > 0 && clone.Elem(0).p.D().Chunked() == nil {
				t.Fatal("the clone of a chunked list is flat")
			}
			if clone.Elem(0).Elem(0) != clone.Elem(1).Field("xs").Elem(0) || clone.Elem(0).Elem(0) == cl.Elem(0) {
				t.Fatal("the clone does not share its copy of the shared leaf")
			}
			for _, tree := range []Node{chunked, clone} {
				got := []string{tree.String(), mustJSON(t, tree), walkTrace(t, tree)}
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("output %d differs:\n got %.300s\nwant %.300s", i, got[i], want[i])
					}
				}
			}
		})
	}
}

func mustJSON(t *testing.T, n Node) string {
	t.Helper()
	b, err := n.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
