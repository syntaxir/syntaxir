package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// indexListLen is the number of the elements of the lists that TestActionIndexPlacesOneElement indexes:
// enough for a chunked list of three levels, so that a read that places every element shows in the counts.
const indexListLen = 4096

// indexList returns a list of indexListLen terminal nodes, element i at [i, i+1): chunked under the distance
// dist if chunked, and flat otherwise (where dist must be 0).
func indexList(chunked bool, dist int32) *valueimpl.Node {
	elems := make([]*valueimpl.Node, indexListLen)
	for i := range elems {
		elems[i] = nodes.Ptr(valueimpl.NewData(valueimpl.MatchKind, int32(i), int32(i+1), valueimpl.FlagTerminal))
	}
	d := valueimpl.NewData(valueimpl.ListKind, dist, indexListLen+dist, 0)
	if chunked {
		d.SetChunked(valueimpl.NewChunked(elems).Shifted(dist))
	} else {
		d.SetElems(elems)
	}
	return nodes.Ptr(d)
}

// TestActionIndexPlacesOneElement checks that the engine's index into a list (the composed index, list.open,
// list.len and list.at) places the element it reads and no other: it allocates nothing for a chunked list whose
// elements stand where they are stored, and one shift object for an element that stands at a distance,
// whether the list places it there, a shift object of the list does, or both. Each read returns the element
// at its resolved range. A read that materializes the elements, as AppendElemsOf does, allocates a slice of them
// or places every element, which the counts tell apart from one placement whatever the length of the list.
func TestActionIndexPlacesOneElement(t *testing.T) {
	p := &Parser{}
	for _, c := range []struct {
		name string
		list *valueimpl.Node
		dist int
		// placed is the number of the shift objects that one read places.
		placed int
	}{
		{"chunked list", indexList(true, 0), 0, 0},
		{"flat list", indexList(false, 0), 0, 0},
		{"chunked list under a distance", indexList(true, 7), 7, 1},
		{"shift object of a flat list", p.shift(indexList(false, 0), 5), 5, 1},
		{"shift object of a chunked list under a distance", p.shift(indexList(true, 7), 5), 12, 1},
	} {
		for _, i := range []int{0, 1, 17, indexListLen / 2, indexListLen - 1} {
			r := any(i)
			// A slab larger than every read takes the shift objects, so that the nodes a read places are
			// the cells it takes from the slab, and the slab allocates nothing during the reads.
			p.NodeSlab = make([]valueimpl.Node, 4*indexListLen)
			before := len(p.NodeSlab)
			v, err := p.actionIndex(c.list, r)
			if err != nil {
				t.Fatalf("%s [%d]: %v", c.name, i, err)
			}
			n, ok := v.(*valueimpl.Node)
			if !ok || n.Start() != i+c.dist || n.End() != i+c.dist+1 {
				t.Fatalf("%s [%d] = %v, want the element at [%d, %d)", c.name, i, v, i+c.dist, i+c.dist+1)
			}
			if placed := before - len(p.NodeSlab); placed != c.placed {
				t.Errorf("%s [%d]: %d nodes placed, want %d", c.name, i, placed, c.placed)
			}
			if allocs := testing.AllocsPerRun(20, func() { _, _ = p.actionIndex(c.list, r) }); allocs != 0 {
				t.Errorf("%s [%d]: %v allocations per read, want 0", c.name, i, allocs)
			}
		}
		if _, err := p.actionIndex(c.list, any(indexListLen)); err == nil {
			t.Errorf("%s: the index of the length reads an element", c.name)
		}
	}
}
