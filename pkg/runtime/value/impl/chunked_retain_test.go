//go:build !sxir_reference_flat_document_runs

package valueimpl

import (
	"fmt"
	"runtime"
	"slices"
	"testing"
	"weak"
)

// retained is a part of a tree, with weak pointers to what the whole tree held and the part does not.
type retained struct {
	name    string
	part    any
	removed []func() bool // whether the object is still there
}

func watch[T any](all []*T, held map[*T]bool) []func() bool {
	var out []func() bool
	for _, x := range all {
		if !held[x] {
			w := weak.Make(x)
			out = append(out, func() bool { return w.Value() != nil })
		}
	}
	return out
}

func set[T any](all []*T) map[*T]bool {
	s := map[*T]bool{}
	for _, x := range all {
		s[x] = true
	}
	return s
}

// chunkedObjects returns the elements and the nodes of c.
func chunkedObjects(c *Chunked[elem]) (values []*elem, nodes []*chunkNode[elem]) {
	if c == nil {
		return nil, nil
	}
	var walk func(n *chunkNode[elem])
	walk = func(n *chunkNode[elem]) {
		nodes = append(nodes, n)
		values = append(values, n.elems...)
		for _, k := range n.kids {
			walk(k)
		}
	}
	walk(c.root)
	return values, nodes
}

// partsObjects returns the first expected item of each element of p, which stands for the element, and the nodes.
func partsObjects(p ptree) (items []*int, nodes []*partNode[pelem, int]) {
	var walk func(n *partNode[pelem, int])
	walk = func(n *partNode[pelem, int]) {
		nodes = append(nodes, n)
		for _, e := range n.elems {
			items = append(items, &e.exp[0])
		}
		for _, k := range n.kids {
			walk(k.node)
		}
	}
	if p.top.node != nil {
		walk(p.top.node)
	}
	return items, nodes
}

func retainElems(start, n int) []pelem {
	out := make([]pelem, n)
	for i := range out {
		at := start + i
		out[i] = pelem{id: at, start: at, end: at + 1, from: at, examined: at + 1, far: at + 1, exp: []int{1, 2, 3, 4}}
	}
	return out
}

// A part of a tree keeps nothing that it does not hold: what a cut leaves out, elements and nodes, is garbage when
// the whole tree is dropped, whatever nodes the trees were joined from. A node whose array was a part of a longer
// one would keep the entries beside it, and a part that is a node of the whole shows it for the halves of a join.
func TestTreePartsKeepOnlyTheirOwn(t *testing.T) {
	var all []retained
	for _, size := range [][2]int{{40, 0}, {17, 20}, {31, 33}, {600, 0}, {500, 530}, {600, 20}, {20, 600}, {1000, 700}, {3000, 2500}} {
		a, b := size[0], size[1]
		list := func() *Chunked[elem] { return Join(NewChunked(elems(0, a)), NewChunked(elems(a, b)), shiftElem) }
		parts := func() ptree {
			return JoinParts(NewParts[pelem, int](retainElems(0, a)), NewParts[pelem, int](retainElems(a, b)))
		}
		// The bounds of the nodes under the root, at which a part is made of whole nodes, and places within a leaf.
		listCuts, partsCuts := []int{1, 5, a - 3, (a + b) / 2, a + b - 1}, []int{1, 5, a - 3, (a + b) / 2, a + b - 1}
		at := 0
		for _, k := range list().root.kids {
			values, _ := chunkedObjects(&Chunked[elem]{root: k})
			at += len(values)
			listCuts = append(listCuts, at)
		}
		at = 0
		for _, k := range parts().top.node.kids {
			at += k.sum.Count
			partsCuts = append(partsCuts, at)
		}
		slices.Sort(listCuts)
		slices.Sort(partsCuts)
		for _, i := range slices.Compact(listCuts) {
			for then, before := range map[int]bool{0: true, 3: true, 1100: true, -1: false} {
				c := list()
				part := c.From(i, shiftElem)
				if before {
					part = c.Before(i, elems(9000, then), shiftElem)
				}
				values, nodes := chunkedObjects(c)
				hv, hn := chunkedObjects(part)
				all = append(all, retained{fmt.Sprintf("list %d+%d cut at %d, before %v, new %d", a, b, i, before, then), part,
					append(watch(values, set(hv)), watch(nodes, set(hn))...)})
			}
		}
		for _, i := range slices.Compact(partsCuts) {
			for then, before := range map[int]bool{0: true, 3: true, 1100: true, -1: false} {
				p := parts()
				part := p.From(i)
				if before {
					part = p.Before(i, retainElems(9000, then))
				}
				items, nodes := partsObjects(p)
				hi, hn := partsObjects(part)
				all = append(all, retained{fmt.Sprintf("parts %d+%d cut at %d, before %v, new %d", a, b, i, before, then), part,
					append(watch(items, set(hi)), watch(nodes, set(hn))...)})
			}
		}
	}
	runtime.GC()
	for _, r := range all {
		kept := 0
		for _, there := range r.removed {
			if there() {
				kept++
			}
		}
		if kept > 0 {
			t.Errorf("%s: the part keeps %d of the %d objects that it does not hold", r.name, kept, len(r.removed))
		}
	}
	runtime.KeepAlive(all)
}
