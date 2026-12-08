package libgo

import (
	"fmt"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/testing/valuetest"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// movedList is a list of n elements at positions 1+i, whose kind goes by i%3: a leaf, a node that has
// a field and no elements (a leaf shortcut that ignored its fields would not move the node of the
// field), and an empty node.
type movedList struct {
	root, earlier *valueimpl.Node   // earlier holds the list of the root before the move
	elems         []*valueimpl.Node // the elements at the start
	fieldNodes    map[int]*valueimpl.Node
	tree          *valueimpl.Chunked[valueimpl.Node]
}

func newMovedList(n int, chunked, emptyRoot bool) *movedList {
	m := &movedList{fieldNodes: map[int]*valueimpl.Node{}}
	for i := range n {
		pos := int32(1 + i)
		switch i % 3 {
		case 0:
			m.elems = append(m.elems, nodeOfData(&Data{Kind: valueimpl.MatchKind, Start: pos, End: pos + 1, Terminal: true}))
		case 1:
			f := nodeOfData(&Data{Kind: valueimpl.MatchKind, Start: pos, End: pos + 1, Terminal: true})
			m.fieldNodes[i] = f
			m.elems = append(m.elems, nodeOfData(&Data{Kind: valueimpl.SeqKind, Start: pos, End: pos + 1, Fields: valueimpl.Fields{{Name: "f", Value: f}}}))
		default:
			m.elems = append(m.elems, nodeOfData(&Data{Kind: valueimpl.MatchKind, Start: pos, End: pos}))
		}
	}
	list := func() *valueimpl.Node {
		d := &Data{Kind: valueimpl.ListKind, Start: 1, End: int32(n + 1)}
		if emptyRoot {
			d.End = 1
		}
		if chunked {
			d.SetChunked(valueimpl.NewChunked(m.elems))
		} else {
			d.SetElems(slices.Clone(m.elems))
		}
		return nodeOfData(d)
	}
	m.root, m.earlier = list(), list()
	if chunked {
		// The list of the root before the move and the root share one tree, as the lists of two
		// parses do.
		D(m.earlier).SetChunked(D(m.root).Chunked())
		m.tree = D(m.root).Chunked()
	}
	return m
}

// TestDocumentMoveChunkedList moves a root whose list is chunked, and the same list flat, by one
// edit, and checks the move of every element and that the list before the move keeps its empty
// nodes as they were, which the tree that the two lists share holds.
func TestDocumentMoveChunkedList(t *testing.T) {
	for _, n := range []int{1, 6, 31, 32, 33, 256, 257, 1000} {
		for _, emptyRoot := range []bool{false, true} {
			var summaries [2]string
			for ci, chunked := range []bool{false, true} {
				t.Run(fmt.Sprintf("n=%d/emptyRoot=%v/chunked=%v", n, emptyRoot, chunked), func(t *testing.T) {
					m := newMovedList(n, chunked, emptyRoot)
					p := &Parser{Document: &documentState{}, edits: []documentEdit{{start: 0, end: 0, delta: 1}}, gen: 1}
					e := &memoEntry{node: m.root, shift: 1, shifted: true}
					if !p.documentMove(e) {
						t.Fatal("the move refused the value")
					}
					got := e.node
					if emptyRoot == (got == m.root) {
						t.Fatalf("the root is the same node: %v, an empty root is copied", got == m.root)
					}
					if (D(got).Chunked() != nil) != chunked || D(got).Len() != n {
						t.Fatalf("the moved list is chunked %v with %d elements, want %v with %d", D(got).Chunked() != nil, D(got).Len(), chunked, n)
					}
					if (D(m.earlier).Chunked() != nil) != chunked || D(m.earlier).Len() != n {
						t.Fatalf("the list before the move is chunked %v with %d elements", D(m.earlier).Chunked() != nil, D(m.earlier).Len())
					}
					if chunked && D(m.earlier).Chunked() != m.tree {
						t.Fatal("the move changed the tree of the list before it")
					}
					var summary []byte
					for i, orig := range m.elems {
						c, before := valuetest.At(D(got).Elem(i)), valuetest.At(D(m.earlier).Elem(i))
						start := int32(2 + i)
						if i%3 == 2 {
							// An empty node is copied and the copy is at the new position; the old node and the
							// list that holds it stay.
							if c == orig || D(c).Start != start || D(c).End != start {
								t.Fatalf("element %d, empty: copied %v, at [%d,%d), want a copy at [%d,%d)", i, c != orig, D(c).Start, D(c).End, start, start)
							}
							if before != orig || D(orig).Start != int32(1+i) || D(orig).End != int32(1+i) {
								t.Fatalf("element %d, empty: the list before the move holds %v, the node is at [%d,%d), want it unmoved at %d", i, before == orig, D(orig).Start, D(orig).End, 1+i)
							}
						} else {
							if c != orig || before != orig || D(orig).Start != start || D(orig).End != start+1 || D(orig).Mark != 1 {
								t.Fatalf("element %d: kept %v and %v, at [%d,%d) of generation %d, want the node in place at [%d,%d) of 1", i, c == orig, before == orig, D(orig).Start, D(orig).End, D(orig).Mark, start, start+1)
							}
						}
						if f := m.fieldNodes[i]; f != nil && (D(f).Start != start || D(f).End != start+1 || D(f).Mark != 1) {
							t.Fatalf("element %d: the node of its field is at [%d,%d) of generation %d, want [%d,%d) of 1", i, D(f).Start, D(f).End, D(f).Mark, start, start+1)
						}
						summary = fmt.Appendf(summary, "%d:%d,%d,%v,%v;", i, D(c).Start, D(c).End, c == orig, before == orig)
					}
					summaries[ci] = string(summary)
				})
			}
			if summaries[0] != summaries[1] {
				t.Errorf("n=%d, emptyRoot=%v: a chunked list moves differently from the flat list of the same elements", n, emptyRoot)
			}
		}
	}
}

// TestDocumentMoveLeafWithFields moves a node that has fields and no elements below the root: the
// move reaches the node of the field.
func TestDocumentMoveLeafWithFields(t *testing.T) {
	f := nodeOfData(&Data{Kind: valueimpl.MatchKind, Start: 1, End: 2, Terminal: true})
	g := nodeOfData(&Data{Kind: valueimpl.SeqKind, Start: 1, End: 2, Fields: valueimpl.Fields{{Name: "f", Value: f}}})
	root := nodeOfData(dataOf(Data{Kind: valueimpl.ListKind, Start: 1, End: 2}.WithElems([]*valueimpl.Node{g})))
	p := &Parser{Document: &documentState{}, edits: []documentEdit{{start: 0, end: 0, delta: 1}}, gen: 1}
	p.documentMove(&memoEntry{node: root, shift: 1, shifted: true})
	if D(g).Start != 2 || D(f).Start != 2 || D(f).End != 3 || D(f).Mark != 1 {
		t.Fatalf("the node at [%d,%d) holds a field node at [%d,%d) of generation %d, want [2,3) and [2,3) of 1", D(g).Start, D(g).End, D(f).Start, D(f).End, D(f).Mark)
	}
}

// TestDocumentMoveNodeWithElements moves a node that has elements and no fields below the root: the
// move reaches its elements, which a leaf shortcut that ignored them would leave in place.
func TestDocumentMoveNodeWithElements(t *testing.T) {
	leaf := nodeOfData(&Data{Kind: valueimpl.MatchKind, Start: 1, End: 2, Terminal: true})
	g := nodeOfData(dataOf(Data{Kind: valueimpl.ListKind, Start: 1, End: 2}.WithElems([]*valueimpl.Node{leaf})))
	root := nodeOfData(dataOf(Data{Kind: valueimpl.ListKind, Start: 1, End: 2}.WithElems([]*valueimpl.Node{g})))
	p := &Parser{Document: &documentState{}, edits: []documentEdit{{start: 0, end: 0, delta: 1}}, gen: 1}
	p.documentMove(&memoEntry{node: root, shift: 1, shifted: true})
	if D(g).Start != 2 || D(leaf).Start != 2 || D(leaf).End != 3 || D(leaf).Mark != 1 {
		t.Fatalf("the node at [%d,%d) holds an element at [%d,%d) of generation %d, want [2,3) and [2,3) of 1", D(g).Start, D(g).End, D(leaf).Start, D(leaf).End, D(leaf).Mark)
	}
}
