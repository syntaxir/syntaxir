package valueimpl

import "iter"

// The elements of a tuple or list value are flat, a slice that the node holds, or, for a list or
// a list value, chunked: a Chunked that Box holds. These methods read both forms. An empty list is
// flat. Every node that is not a tuple or a list has no elements.

// Chunked returns the tree of the elements of d if d is a chunked list or list value, and nil
// otherwise. It is the one test of whether a node is a chunked list.
func (d *Data[N]) Chunked() *Chunked[N] {
	if d.children != nil {
		return nil
	}
	if s := ShapeOfKind(d.Kind, d.Terminal); s != ShapeList && s != ShapeListValue {
		return nil
	}
	c, _ := d.Box.(*Chunked[N])
	return c
}

// The methods that every reader calls (Len, Elem, All) keep the flat case small enough to be
// inlined and leave the rest to a function of its own.

// Len returns the number of the elements of d.
func (d *Data[N]) Len() int {
	if d.children != nil {
		return len(d.children)
	}
	return d.chunkedLen()
}

//go:noinline
func (d *Data[N]) chunkedLen() int { return d.Chunked().Len() }

// Elem returns the element i of d. It panics if i is out of the range [0, Len()).
func (d *Data[N]) Elem(i int) *N {
	if d.children != nil {
		return d.children[i]
	}
	return d.chunkedElem(i)
}

//go:noinline
func (d *Data[N]) chunkedElem(i int) *N { return d.Chunked().Elem(i) }

// All returns the elements of d in order.
func (d *Data[N]) All() iter.Seq2[int, *N] {
	if d.children == nil {
		return d.chunkedAll()
	}
	return func(yield func(int, *N) bool) {
		for i, c := range d.children {
			if !yield(i, c) {
				return
			}
		}
	}
}

//go:noinline
func (d *Data[N]) chunkedAll() iter.Seq2[int, *N] { return d.Chunked().All() }

// Flat returns the elements of d and true if they are flat, and nil and false if d is a chunked
// list. The slice is the node's own, for code that builds or moves the node's elements in place.
func (d *Data[N]) Flat() ([]*N, bool) {
	if d.children != nil {
		return d.children, true
	}
	if d.Chunked() != nil {
		return nil, false
	}
	return nil, true
}

// MaterializeElems returns the elements of d as a slice: the node's own if they are flat, and a
// new slice, built in time proportional to the length, if d is a chunked list.
func (d *Data[N]) MaterializeElems() []*N {
	if d.children != nil {
		return d.children
	}
	if c := d.Chunked(); c != nil {
		return c.AppendTo(make([]*N, 0, c.Len()))
	}
	return nil
}

// SetElems makes elems the flat elements of d, replacing those it held.
func (d *Data[N]) SetElems(elems []*N) {
	if d.children == nil && d.Chunked() != nil {
		d.Box = nil
	}
	d.children = elems
}

// SetChunked makes c the elements of the list or list value d, replacing those it held. An empty
// c makes them flat and empty. It panics if d is not a list or a list value.
func (d *Data[N]) SetChunked(c *Chunked[N]) {
	if s := ShapeOfKind(d.Kind, d.Terminal); s != ShapeList && s != ShapeListValue {
		panic("valueimpl: a chunked list in a node that is not a list")
	}
	d.children = nil
	if c.Len() == 0 {
		d.Box = nil
		return
	}
	d.Box = c
}

// WithElems returns d with elems as its flat elements, for building a node in one expression.
func (d Data[N]) WithElems(elems []*N) Data[N] {
	d.children = elems
	return d
}

// WithElemsOf returns d holding the elements of src in the form src holds them, sharing the slice
// or the tree. The result is chunked only if src is and d is a list or a list value; a node of
// another shape gets the elements of a chunked src as a new flat slice.
func (d Data[N]) WithElemsOf(src *Data[N]) Data[N] {
	if c := src.Chunked(); c != nil {
		if s := ShapeOfKind(d.Kind, d.Terminal); s == ShapeList || s == ShapeListValue {
			d.children, d.Box = nil, c
			return d
		}
	}
	d.children = src.MaterializeElems()
	return d
}

// AppendElems appends the elements of d to dst in order.
func (d *Data[N]) AppendElems(dst []*N) []*N {
	if d.children != nil {
		return append(dst, d.children...)
	}
	return d.Chunked().AppendTo(dst)
}

// SetElem makes x the element i of d: in place if the elements are flat, and by a new path in the
// tree if d is a chunked list, whose chunks other lists may share. It panics if i is out of the
// range [0, Len()).
func (d *Data[N]) SetElem(i int, x *N) {
	if d.children != nil {
		d.children[i] = x
		return
	}
	d.Box = d.Chunked().With(i, x)
}
