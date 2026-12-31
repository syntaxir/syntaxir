//go:build !sxir_budget_controls_reference

package state

import (
	"fmt"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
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
			m.elems = append(m.elems, nodes.Ptr(valueimpl.NewData(valueimpl.MatchKind, pos, pos+1, valueimpl.FlagTerminal)))
		case 1:
			f := nodes.Ptr(valueimpl.NewData(valueimpl.MatchKind, pos, pos+1, valueimpl.FlagTerminal))
			m.fieldNodes[i] = f
			m.elems = append(m.elems, nodes.Ptr(valueimpl.NewData(valueimpl.SeqKind, pos, pos+1, 0).WithFields(valueimpl.Fields{{Name: "f", Value: f}})))
		default:
			m.elems = append(m.elems, nodes.Ptr(valueimpl.NewData(valueimpl.MatchKind, pos, pos, 0)))
		}
	}
	list := func() *valueimpl.Node {
		d := valueimpl.NewData(valueimpl.ListKind, 1, int32(n+1), 0)
		if emptyRoot {
			d.End = 1
		}
		if chunked {
			d.SetChunked(valueimpl.NewChunked(m.elems))
		} else {
			d.SetElems(slices.Clone(m.elems))
		}
		return nodes.Ptr(d)
	}
	m.root, m.earlier = list(), list()
	if chunked {
		// The list of the root before the move and the root share one tree, as the lists of two
		// parses do.
		nodes.D(m.earlier).SetChunked(nodes.D(m.root).Chunked())
		m.tree = nodes.D(m.root).Chunked()
	}
	return m
}

// TestDocMoveChunkedList brings a root whose list is chunked, and the same list flat, up to date after
// one edit, and checks that the entry holds the root under one shift, that every element and the node
// of every field reads at the new position through it, that no node changed, and that both forms
// charge the same units.
func TestDocMoveChunkedList(t *testing.T) {
	if !DocumentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	t.Parallel()
	for _, n := range []int{1, 6, 31, 32, 33, 256, 257, 1000} {
		for _, emptyRoot := range []bool{false, true} {
			var summaries [2]string
			var charges [2]uint64
			for ci, chunked := range []bool{false, true} {
				t.Run(fmt.Sprintf("n=%d/emptyRoot=%v/chunked=%v", n, emptyRoot, chunked), func(t *testing.T) {
					m := newMovedList(n, chunked, emptyRoot)
					p := docParser()
					p.Edits = append(p.Edits, DocEdit{Delta: 1})
					p.Gen = 1
					e := docEntry(nodeStart(m.root), CtxResult{Node: m.root, Ok: true}, 0, 1)
					charges[ci] = spent(p, func() { p.shiftResult(e) })
					got := e.value()
					if !got.IsShift() || valueimpl.Target(got) != m.root || e.shift() != 0 {
						t.Fatalf("the entry holds a shift %v of the root %v, shift %d left", got.IsShift(), valueimpl.Target(got) == m.root, e.shift())
					}
					if (nodes.D(m.root).Chunked() != nil) != chunked || got.Len() != n {
						t.Fatalf("the shifted list is chunked %v with %d elements, want %v with %d", nodes.D(m.root).Chunked() != nil, got.Len(), chunked, n)
					}
					if chunked && (nodes.D(m.earlier).Chunked() != m.tree || nodes.D(m.root).Chunked() != m.tree) {
						t.Fatal("the shift changed the tree of the list")
					}
					elems := resolvedElems(got)
					var summary []byte
					for i, orig := range m.elems {
						c, before := elems[i], valuetest.At(nodes.D(m.earlier).Elem(i))
						start, end := 2+i, 3+i
						if i%3 == 2 {
							end = start
						}
						if valueimpl.Target(c) != orig || c.Start() != start || c.End() != end {
							t.Fatalf("element %d: target kept %v, at [%d,%d), want [%d,%d)", i, valueimpl.Target(c) == orig, c.Start(), c.End(), start, end)
						}
						if before != orig || int(nodes.D(orig).Start) != start-1 || int(nodes.D(orig).End) != end-1 {
							t.Fatalf("element %d: the list before the edit holds %v, the node is at [%d,%d), want it unchanged", i, before == orig, nodes.D(orig).Start, nodes.D(orig).End)
						}
						if f := m.fieldNodes[i]; f != nil {
							v, _ := nodes.FieldOf(c, "f")
							if fn, _ := v.(*valueimpl.Node); fn == nil || valueimpl.Target(fn) != f || fn.Start() != start || fn.End() != start+1 || int(nodes.D(f).Start) != start-1 {
								t.Fatalf("element %d: the node of its field reads %v, stored at [%d,%d)", i, v, nodes.D(f).Start, nodes.D(f).End)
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
			if charges[0] != charges[1] || charges[0] != 1 {
				t.Errorf("n=%d, emptyRoot=%v: the shift charges %d units flat and %d chunked, want 1", n, emptyRoot, charges[0], charges[1])
			}
		}
	}
}

// TestDocMoveLeafWithFields brings a root up to date below which a node has fields and no elements:
// the node of the field reads at the new position through the shift, and stays as it was.
func TestDocMoveLeafWithFields(t *testing.T) {
	t.Parallel()
	f := nodes.Ptr(nodes.Data{Start: 1, End: 2})
	g := nodes.Ptr(valueimpl.NewData(nil, 1, 2, 0).WithFields(valueimpl.Fields{{Name: "f", Value: f}}))
	root := nodes.Ptr(nodes.Data{Start: 1, End: 2}.WithElems([]*valueimpl.Node{g}))
	p := docParser()
	p.Edits = append(p.Edits, DocEdit{Delta: 1})
	p.Gen = 1
	e := docEntry(nodeStart(root), CtxResult{Node: root, Ok: true}, 0, 1)
	p.shiftResult(e)
	sg := resolvedElems(e.value())[0]
	v, _ := nodes.FieldOf(sg, "f")
	sf, _ := v.(*valueimpl.Node)
	if sg.Start() != 2 || sf == nil || sf.Start() != 2 || sf.End() != 3 || nodes.D(g).Start != 1 || nodes.D(f).Start != 1 {
		t.Fatalf("the node reads at %d and holds a field node %v; stored at %d and %d", sg.Start(), sf, nodes.D(g).Start, nodes.D(f).Start)
	}
}

// TestDocMoveNodeWithElements brings a root up to date below which a node has elements and no fields:
// its elements read at the new position through the shift, and stay as they were.
func TestDocMoveNodeWithElements(t *testing.T) {
	if !DocumentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	t.Parallel()
	leaf := nodes.Ptr(nodes.Data{Start: 1, End: 2})
	g := nodes.Ptr(valueimpl.NewData(valueimpl.ListKind, 1, 2, 0).WithElems([]*valueimpl.Node{leaf}))
	root := nodes.Ptr(valueimpl.NewData(valueimpl.ListKind, 1, 2, 0).WithElems([]*valueimpl.Node{g}))
	p := docParser()
	p.Edits = append(p.Edits, DocEdit{Delta: 1})
	p.Gen = 1
	e := docEntry(nodeStart(root), CtxResult{Node: root, Ok: true}, 0, 1)
	p.shiftResult(e)
	sg := resolvedElems(e.value())[0]
	sl := resolvedElems(sg)[0]
	if sg.Start() != 2 || sl.Start() != 2 || sl.End() != 3 || valueimpl.Target(sl) != leaf || nodes.D(leaf).Start != 1 || nodes.D(g).Start != 1 {
		t.Fatalf("the node reads at %d and its element at [%d,%d); stored at %d and %d", sg.Start(), sl.Start(), sl.End(), nodes.D(g).Start, nodes.D(leaf).Start)
	}
}
