package valueimpl

import (
	"runtime"
	"slices"
	"testing"
	"weak"
)

// aliveElems collects the garbage and returns the numbers of the elements that refs still reaches.
func aliveElems(refs []weak.Pointer[elem]) []int {
	runtime.GC()
	var alive []int
	for i, r := range refs {
		if r.Value() != nil {
			alive = append(alive, i)
		}
	}
	return alive
}

// TestChunkedKeepsOnlyItsElements checks the lifetimes of the elements of a list that a split, a join or
// a finger makes: when the lists it was built from are dropped, it keeps its own elements alive and no
// other. A leaf that shared the array of a leaf it was cut from would keep up to chunkMax more.
func TestChunkedKeepsOnlyItsElements(t *testing.T) {
	const n = 1000
	span := func(from, to int) []int {
		var out []int
		for i := from; i < to; i++ {
			out = append(out, i)
		}
		return out
	}
	for _, c := range []struct {
		name string
		make func(es []*elem) *Chunked[*elem]
		want []int
	}{
		{"the whole list", func(es []*elem) *Chunked[*elem] { return NewChunked(es) }, span(0, n)},
		{"a list from a part of a longer array", func(es []*elem) *Chunked[*elem] { return NewChunked(es[7:20]) }, span(7, 20)},
		{"the last element", func(es []*elem) *Chunked[*elem] {
			c, _ := NewChunked(es).SuffixCounted(n-1, shiftElem)
			return c
		}, span(n-1, n)},
		{"a suffix from the middle of a leaf", func(es []*elem) *Chunked[*elem] {
			c, _ := NewChunked(es).SuffixCounted(501, shiftElem)
			return c
		}, span(501, n)},
		{"the first element", func(es []*elem) *Chunked[*elem] {
			c, _, _ := NewChunked(es).SplitCounted(1, shiftElem)
			return c
		}, span(0, 1)},
		{"a prefix up to the middle of a leaf", func(es []*elem) *Chunked[*elem] {
			c, _, _ := NewChunked(es).SplitCounted(499, shiftElem)
			return c
		}, span(0, 499)},
		{"the last element of a join that split a leaf", func(es []*elem) *Chunked[*elem] {
			j, _ := JoinCounted(NewChunked(es[:chunkMax-1]), NewChunked(es[chunkMax-1:2*chunkMax-2]), shiftElem)
			c, _ := j.SuffixCounted(2*chunkMax-3, shiftElem)
			return c
		}, span(2*chunkMax-3, 2*chunkMax-2)},
		{"both ends of a list without its middle", func(es []*elem) *Chunked[*elem] {
			whole := NewChunked(es)
			a, _, _ := whole.SplitCounted(3, shiftElem)
			b, _ := whole.SuffixCounted(n-3, shiftElem)
			c, _ := JoinCounted(a, b, shiftElem)
			return c
		}, append(span(0, 3), span(n-3, n)...)},
	} {
		t.Run(c.name, func(t *testing.T) {
			refs := make([]weak.Pointer[elem], n)
			list := func() *Chunked[*elem] {
				es := elems(0, n)
				for i, e := range es {
					refs[i] = weak.Make(e)
				}
				return c.make(es)
			}()
			if got := aliveElems(refs); !slices.Equal(got, c.want) {
				t.Errorf("the list keeps %d elements alive, %v, want its own %d", len(got), got, len(c.want))
			}
			runtime.KeepAlive(list)
			list = nil
			if got := aliveElems(refs); len(got) != 0 {
				t.Errorf("%d elements outlive the list", len(got))
			}
		})
	}
}

// TestMadeBytes checks the size that Made reports: a slot for each element of a leaf, of the size of
// the slot's type, and a pointer for each child of an inner node.
func TestMadeBytes(t *testing.T) {
	const n = 100 // four leaves under a root
	_, pointers := NewChunkedCounted(make([]*elem, n))
	_, values := NewChunkedCounted(make([]any, n))
	if pointers.Nodes != 5 || pointers.Entries != n+4 || pointers.Bytes != 8*n+8*4 {
		t.Errorf("a list of pointers: %+v", pointers)
	}
	if values.Nodes != 5 || values.Entries != n+4 || values.Bytes != 16*n+8*4 {
		t.Errorf("a list of interface values: %+v", values)
	}
	c := NewChunked(make([]any, n))
	seen := map[any]struct{}{}
	if got := c.Unseen(seen); got != values {
		t.Errorf("Unseen counts %+v, the constructor %+v", got, values)
	}
	if got := c.Unseen(seen); got != (Made{}) {
		t.Errorf("Unseen counts %+v of a list counted before", got)
	}
}
