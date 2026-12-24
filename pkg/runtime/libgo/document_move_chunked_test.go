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
			m.elems = append(m.elems, nodeOfData(new(valueimpl.NewData(valueimpl.MatchKind, pos, pos+1, valueimpl.FlagTerminal))))
		case 1:
			f := nodeOfData(new(valueimpl.NewData(valueimpl.MatchKind, pos, pos+1, valueimpl.FlagTerminal)))
			m.fieldNodes[i] = f
			m.elems = append(m.elems, nodeOfData(new(valueimpl.NewData(valueimpl.SeqKind, pos, pos+1, 0).WithFields(valueimpl.Fields{{Name: "f", Value: f}}))))
		default:
			m.elems = append(m.elems, nodeOfData(new(valueimpl.NewData(valueimpl.MatchKind, pos, pos, 0))))
		}
	}
	list := func() *valueimpl.Node {
		d := new(valueimpl.NewData(valueimpl.ListKind, 1, int32(n+1), 0))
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

// TestDocumentMoveChunkedList brings a root whose list is chunked, and the same list flat, up to
// date after one edit, and checks that the entry holds the root under one shift, which the entry
// keeps, that every element and the node of every field reads at the new position through it, and
// that no node changed: the list before the edit, which shares the nodes and the tree, keeps its
// positions.
func TestDocumentMoveChunkedList(t *testing.T) {
	if !documentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	for _, n := range []int{1, 6, 31, 32, 33, 256, 257, 1000} {
		for _, emptyRoot := range []bool{false, true} {
			var summaries [2]string
			for ci, chunked := range []bool{false, true} {
				t.Run(fmt.Sprintf("n=%d/emptyRoot=%v/chunked=%v", n, emptyRoot, chunked), func(t *testing.T) {
					m := newMovedList(n, chunked, emptyRoot)
					p := &Parser{Document: &documentState{}, edits: []documentEdit{{start: 0, end: 0, delta: 1}}, gen: 1}
					e := &memoEntry{node: m.root, memoSide: docSide(1)}
					if !p.documentMove(e) {
						t.Fatal("the move refused the value")
					}
					got := e.node
					if !got.IsShift() || valueimpl.Target(got) != m.root || e.shift() != 0 {
						t.Fatalf("the entry holds a shift %v of the root %v, shift %d left: want the root under one shift", got.IsShift(), valueimpl.Target(got) == m.root, e.shift())
					}
					p.documentMove(e)
					if e.node != got {
						t.Fatal("a second hit in the parse returned another value")
					}
					if (D(m.root).Chunked() != nil) != chunked || got.Len() != n {
						t.Fatalf("the shifted list is chunked %v with %d elements, want %v with %d", D(m.root).Chunked() != nil, got.Len(), chunked, n)
					}
					if chunked && (D(m.earlier).Chunked() != m.tree || D(m.root).Chunked() != m.tree) {
						t.Fatal("the shift changed the tree of the list")
					}
					if st, en := nodeSpan(got); st != 2 || en != int(D(m.root).End)+1 {
						t.Fatalf("the shifted root is at [%d,%d), want [2,%d)", st, en, D(m.root).End+1)
					}
					elems := p.seqNodes(nodeElems(got))
					var summary []byte
					for i, orig := range m.elems {
						c, before := elems[i], valuetest.At(D(m.earlier).Elem(i))
						start, end := 2+i, 3+i
						if i%3 == 2 {
							end = start
						}
						if valueimpl.Target(c) != orig || c.Start() != start || c.End() != end {
							t.Fatalf("element %d: target kept %v, at [%d,%d), want [%d,%d)", i, valueimpl.Target(c) == orig, c.Start(), c.End(), start, end)
						}
						if before != orig || int(D(orig).Start) != start-1 || int(D(orig).End) != end-1 {
							t.Fatalf("element %d: the list before the edit holds %v, the node is at [%d,%d), want it unchanged at [%d,%d)", i, before == orig, D(orig).Start, D(orig).End, start-1, end-1)
						}
						if f := m.fieldNodes[i]; f != nil {
							v, _ := p.nodeField(c, "f")
							if fn, _ := v.(*valueimpl.Node); fn == nil || valueimpl.Target(fn) != f || fn.Start() != start || fn.End() != start+1 || int(D(f).Start) != start-1 {
								t.Fatalf("element %d: the node of its field reads %v, stored at [%d,%d)", i, v, D(f).Start, D(f).End)
							}
						}
						summary = fmt.Appendf(summary, "%d:%d,%d;", i, c.Start(), c.End())
					}
					summaries[ci] = string(summary)
				})
			}
			if summaries[0] != summaries[1] {
				t.Errorf("n=%d, emptyRoot=%v: a chunked list reads differently from the flat list of the same elements", n, emptyRoot)
			}
		}
	}
}

// TestDocumentMoveLeafWithFields brings a root up to date below which a node has fields and no
// elements: the node of the field reads at the new position through the shift, and stays as it was.
func TestDocumentMoveLeafWithFields(t *testing.T) {
	f := nodeOfData(new(valueimpl.NewData(valueimpl.MatchKind, 1, 2, valueimpl.FlagTerminal)))
	g := nodeOfData(new(valueimpl.NewData(valueimpl.SeqKind, 1, 2, 0).WithFields(valueimpl.Fields{{Name: "f", Value: f}})))
	root := nodeOfData(dataOf(valueimpl.NewData(valueimpl.ListKind, 1, 2, 0).WithElems([]*valueimpl.Node{g})))
	p := &Parser{Document: &documentState{}, edits: []documentEdit{{start: 0, end: 0, delta: 1}}, gen: 1}
	e := &memoEntry{node: root, memoSide: docSide(1)}
	p.documentMove(e)
	sg := p.seqNodes(nodeElems(e.node))[0]
	v, _ := p.nodeField(sg, "f")
	sf, _ := v.(*valueimpl.Node)
	if sg.Start() != 2 || sf == nil || sf.Start() != 2 || sf.End() != 3 || D(g).Start != 1 || D(f).Start != 1 {
		t.Fatalf("the node reads at %d and holds a field node %v; stored at %d and %d, want 2, [2,3) and 1, 1", sg.Start(), sf, D(g).Start, D(f).Start)
	}
}

// TestDocumentMoveNodeWithElements brings a root up to date below which a node has elements and no
// fields: its elements read at the new position through the shift, and stay as they were.
func TestDocumentMoveNodeWithElements(t *testing.T) {
	if !documentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	leaf := nodeOfData(new(valueimpl.NewData(valueimpl.MatchKind, 1, 2, valueimpl.FlagTerminal)))
	g := nodeOfData(dataOf(valueimpl.NewData(valueimpl.ListKind, 1, 2, 0).WithElems([]*valueimpl.Node{leaf})))
	root := nodeOfData(dataOf(valueimpl.NewData(valueimpl.ListKind, 1, 2, 0).WithElems([]*valueimpl.Node{g})))
	p := &Parser{Document: &documentState{}, edits: []documentEdit{{start: 0, end: 0, delta: 1}}, gen: 1}
	e := &memoEntry{node: root, memoSide: docSide(1)}
	p.documentMove(e)
	sg := p.seqNodes(nodeElems(e.node))[0]
	sl := p.seqNodes(nodeElems(sg))[0]
	if sg.Start() != 2 || sl.Start() != 2 || sl.End() != 3 || valueimpl.Target(sl) != leaf || D(leaf).Start != 1 || D(g).Start != 1 {
		t.Fatalf("the node reads at %d and its element at [%d,%d); stored at %d and %d", sg.Start(), sl.Start(), sl.End(), D(g).Start, D(leaf).Start)
	}
}
