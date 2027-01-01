package state

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// textNodes returns n string nodes, node i stored at [from+i, from+i+1).
func textNodes(from, n int) []*valueimpl.Node {
	elems := make([]*valueimpl.Node, n)
	for i := range elems {
		at := int32(from + i)
		elems[i] = nodes.Ptr(valueimpl.NewString(valueimpl.MatchKind, at, at+1, "x", valueimpl.FlagTerminal))
	}
	return elems
}

// listHolding returns the list value of elems, which it holds flat, or chunked.
func listHolding(elems []*valueimpl.Node, chunked bool) *valueimpl.Node {
	d := valueimpl.NewData(valueimpl.ListValueKind, int32(elems[0].Start()), int32(elems[len(elems)-1].End()), 0)
	if chunked {
		d.SetChunked(valueimpl.NewChunked(elems))
	} else {
		d.SetElems(elems)
	}
	return nodes.Ptr(d)
}

// TestReadsOfMovedListPlaceWhatTheyTake checks that an action that reads a list which a Document reused at
// another position places the elements that the read takes and no other, whatever the length of the list
// and however it holds its elements: one for an index, none for len, none for a cast that examines no
// element (to []_, or to a tuple of another length), and one for a cast that stops at the first. Two
// indexes of one element give the same node: the same stored node at the same distance.
func TestReadsOfMovedListPlaceWhatTheyTake(t *testing.T) {
	const dist = 7
	list := func(elem byte) *program.FieldType {
		return &program.FieldType{Kind: program.FtList, Elem: &program.FieldType{Kind: elem}}
	}
	for _, n := range []int{10, 100, 1000, 10000} {
		for _, chunked := range []bool{false, true} {
			p := &Parser{}
			// A Document reuses a value that an edit moved under one shift.
			l := p.shift(listHolding(textNodes(0, n), chunked), dist)
			// Only a list is chunked.
			d := valueimpl.NewData(valueimpl.TupleValueKind, 0, int32(n), 0)
			d.SetElems(textNodes(0, n))
			tuple := p.shift(nodes.Ptr(d), dist)
			index := func(i int) func(*testing.T) {
				return func(t *testing.T) {
					v, err := p.actionIndex(l, i)
					if x, ok := v.(*valueimpl.Node); err != nil || !ok || x.Start() != i+dist || x.End() != i+dist+1 {
						t.Errorf("element %d is %v, %v, want a node at [%d, %d)", i, v, err, i+dist, i+dist+1)
					}
				}
			}
			for _, c := range []struct {
				name   string
				read   func(*testing.T)
				placed int
			}{
				{"first", index(0), 1},
				{"middle", index(n / 2), 1},
				{"last", index(n - 1), 1},
				{"out of range", func(t *testing.T) {
					if v, err := p.actionIndex(l, n); err == nil {
						t.Errorf("the index of the length reads %v", v)
					}
				}, 0},
				{"len", func(t *testing.T) {
					if v, err := p.actionLength(l); err != nil || v != any(n) {
						t.Errorf("len is %v, %v, want %d", v, err, n)
					}
				}, 0},
				{"cast to []_", func(t *testing.T) {
					if !p.actionConforms(list(program.FtTop), l) {
						t.Error("the list is no []_")
					}
				}, 0},
				{"cast to []int", func(t *testing.T) {
					if p.actionConforms(list(program.FtInt), l) {
						t.Error("a list of nodes is an []int")
					}
				}, 1},
				{"cast to a tuple of another length", func(t *testing.T) {
					one := &program.FieldType{Kind: program.FtTuple, Alts: []*program.FieldType{{Kind: program.FtTop}}}
					if p.actionConforms(one, tuple) {
						t.Errorf("a tuple of %d elements is a tuple of one", n)
					}
				}, 0},
			} {
				t.Run(fmt.Sprintf("n=%d/chunked=%v/%s", n, chunked, c.name), func(t *testing.T) {
					// A slab with room for every element takes the shift objects, one cell for each.
					p.NodeSlab = make([]valueimpl.Node, 2*n)
					c.read(t)
					if placed := 2*n - len(p.NodeSlab); placed != c.placed {
						t.Errorf("the read places %d elements, want %d", placed, c.placed)
					}
				})
			}
			a, errA := p.actionIndex(l, n/2)
			b, errB := p.actionIndex(l, n/2)
			x, okX := a.(*valueimpl.Node)
			y, okY := b.(*valueimpl.Node)
			if errA != nil || errB != nil || !okX || !okY {
				t.Fatalf("n=%d, chunked %v: the indexes give %v, %v and %v, %v", n, chunked, a, errA, b, errB)
			}
			tx, dx := valueimpl.Follow(x, 0)
			ty, dy := valueimpl.Follow(y, 0)
			if tx != ty || dx != dy {
				t.Errorf("n=%d, chunked %v: two indexes of one element give different nodes", n, chunked)
			}
		}
	}
}

// TestIndexInsideMovedListPlacesOneElementPerIndex checks that an index into a list that an index into a
// moved list gives, as $xs[i][j], places two nodes whatever the lengths of both lists and however each
// holds its elements: the inner list, and the element of it.
func TestIndexInsideMovedListPlacesOneElementPerIndex(t *testing.T) {
	const dist = 7
	for _, size := range []struct{ outer, inner int }{{10, 10}, {10, 1000}, {1000, 10}, {10, 10000}, {10000, 10}} {
		for _, chunked := range []struct{ outer, inner bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
			t.Run(fmt.Sprintf("size=%v/chunked=%v", size, chunked), func(t *testing.T) {
				lists := make([]*valueimpl.Node, size.outer)
				for i := range lists {
					lists[i] = listHolding(textNodes(i*size.inner, size.inner), chunked.inner)
				}
				p := &Parser{}
				l := p.shift(listHolding(lists, chunked.outer), dist)
				for _, at := range []struct{ i, j int }{{0, 0}, {size.outer / 2, size.inner / 2}, {size.outer - 1, size.inner - 1}} {
					// A slab with room for the elements of both lists takes the shift objects, one cell for each.
					room := 2 * (size.outer + size.inner)
					p.NodeSlab = make([]valueimpl.Node, room)
					inner, err := p.actionIndex(l, at.i)
					if err != nil {
						t.Fatalf("[%d]: %v", at.i, err)
					}
					v, err := p.actionIndex(inner, at.j)
					start := at.i*size.inner + at.j + dist
					if x, ok := v.(*valueimpl.Node); err != nil || !ok || x.Start() != start || x.End() != start+1 {
						t.Errorf("[%d][%d] is %v, %v, want a node at [%d, %d)", at.i, at.j, v, err, start, start+1)
					}
					if placed := room - len(p.NodeSlab); placed != 2 {
						t.Errorf("[%d][%d] places %d nodes, want 2", at.i, at.j, placed)
					}
				}
			})
		}
	}
}
