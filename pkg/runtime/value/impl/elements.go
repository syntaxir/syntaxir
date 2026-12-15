package valueimpl

import "iter"

// The elements of a tuple or list value are flat, a slice that the node holds, or, for a list or
// a list value, chunked: a Chunked that Box holds, which the flag chunked records. These methods
// read both forms. An empty list is flat. Every node that is not a tuple or a list has no elements.
//
// The methods that every reader calls keep the flat case to a test of the flag, with no call, so
// that they are inlined, also as the instantiation for the shape of a node type that a caller
// outside this package reaches; the chunked case is a field of the tree (Len) or a function of its
// own, as a call counts against the inlining budget of the method and of its callers.
//
// A chunked list carries distances on its entries (Chunked), so the readers return an element with
// the distance of its path, which is 0 for a flat list, and the methods that copy elements into a
// slice or a path take the Shifter that makes the shifts of elements under a distance.

// Chunked returns the tree of the elements of d if d is a chunked list or list value, and nil
// otherwise.
func (d *Data[N]) Chunked() *Chunked[N] {
	if !d.chunked {
		return nil
	}
	return d.Box.(*Chunked[N])
}

// IsBox reports whether d is a box node holding a value. A list or list value holds the tree of a
// chunked list in the same field, which the flag chunked tells apart.
func (d *Data[N]) IsBox() bool { return d.Box != nil && !d.chunked }

// Len returns the number of the elements of d.
func (d *Data[N]) Len() int {
	if !d.chunked {
		return len(d.children)
	}
	return d.Box.(*Chunked[N]).Len()
}

// Elem returns the element i of d and the distance of its path. It panics if i is out of the range [0, Len()).
func (d *Data[N]) Elem(i int) (*N, int32) {
	if !d.chunked {
		return d.children[i], 0
	}
	return d.chunkedElem(i)
}

//go:noinline
func (d *Data[N]) chunkedElem(i int) (*N, int32) { return d.Chunked().Elem(i) }

// All returns the elements of d in order, with the index of each and the distance of its path: a chunked list in constant time
// per element, where Elem takes time logarithmic in its length for each.
func (d *Data[N]) All() iter.Seq2[int, Ref[N]] {
	if d.chunked {
		return d.chunkedAll()
	}
	children := d.children
	return func(yield func(int, Ref[N]) bool) {
		for i, c := range children {
			if !yield(i, Ref[N]{Node: c}) {
				return
			}
		}
	}
}

//go:noinline
func (d *Data[N]) chunkedAll() iter.Seq2[int, Ref[N]] { return d.Chunked().All() }

// Backward returns the elements of d from the last to the first, with the index of each.
func (d *Data[N]) Backward() iter.Seq2[int, Ref[N]] {
	if d.chunked {
		return d.chunkedBackward()
	}
	children := d.children
	return func(yield func(int, Ref[N]) bool) {
		for i := len(children) - 1; i >= 0; i-- {
			if !yield(i, Ref[N]{Node: children[i]}) {
				return
			}
		}
	}
}

//go:noinline
func (d *Data[N]) chunkedBackward() iter.Seq2[int, Ref[N]] { return d.Chunked().Backward() }

// Cursor returns a cursor at the first element of d, which reads a flat or a chunked list alike.
func (d *Data[N]) Cursor() ElemCursor[N] {
	if !d.chunked {
		return ElemCursor[N]{leaf: d.children}
	}
	return d.Chunked().Cursor()
}

// Flat returns the elements of d and true if they are flat, and nil and false if d is a chunked
// list. The slice is the node's own, for code that builds or moves the node's elements in place.
func (d *Data[N]) Flat() ([]*N, bool) {
	return d.children, !d.chunked
}

// MaterializeElems returns the elements of d as a slice: the node's own if they are flat, and a
// new slice, built in time proportional to the length, if d is a chunked list, where an element
// under a distance is the shift that shift makes of it.
func (d *Data[N]) MaterializeElems(shift Shifter[N]) []*N {
	if !d.chunked {
		return d.children
	}
	return d.chunkedAppend(nil, shift)
}

// MaterializeElemsAt is MaterializeElems for d reached at the distance dist: each element is the
// shift that shift makes of it under dist plus the distance its list places it at. At a distance
// other than 0 the slice is new.
func (d *Data[N]) MaterializeElemsAt(dist int32, shift Shifter[N]) []*N {
	if dist == 0 {
		return d.MaterializeElems(shift)
	}
	return d.AppendElemsAt(make([]*N, 0, d.Len()), dist, shift)
}

// AppendElemsAt is AppendElems for d reached at the distance dist, as MaterializeElemsAt makes the
// elements.
//
// It reads the elements without the iterator of All: the body of a loop over that iterator is a
// function value that the iterator keeps, which would hold shift and so make the caller allocate
// the shifter it passes, on every call and also at the distance 0, where no element is shifted.
func (d *Data[N]) AppendElemsAt(dst []*N, dist int32, shift Shifter[N]) []*N {
	if dist == 0 {
		return d.AppendElems(dst, shift)
	}
	if d.chunked {
		return d.chunkedAppendAt(dst, dist, shift)
	}
	for _, c := range d.children {
		dst = append(dst, shift(c, dist))
	}
	return dst
}

//go:noinline
func (d *Data[N]) chunkedAppendAt(dst []*N, dist int32, shift Shifter[N]) []*N {
	return d.Chunked().AppendToAt(dst, dist, shift)
}

//go:noinline
func (d *Data[N]) chunkedAppend(dst []*N, shift Shifter[N]) []*N {
	c := d.Chunked()
	if dst == nil {
		dst = make([]*N, 0, c.Len())
	}
	return c.AppendTo(dst, shift)
}

// SetElems makes elems the flat elements of d, replacing those it held.
func (d *Data[N]) SetElems(elems []*N) {
	if d.chunked {
		d.Box, d.chunked = nil, false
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
		d.Box, d.chunked = nil, false
		return
	}
	d.Box, d.chunked = c, true
}

// InitElems makes elems the flat elements of d, which holds no elements (a node being built). It
// is WithElems for a d that the caller holds, which it changes in place instead of copying it.
func (d *Data[N]) InitElems(elems []*N) { d.children = elems }

// WithElems returns d with elems as its flat elements, for building a node in one expression. d
// holds no elements before (a node being built).
func (d Data[N]) WithElems(elems []*N) Data[N] {
	d.children = elems
	return d
}

// InitElemsOf gives d, which holds no elements (a node being built), the elements of src in the
// form src holds them, sharing the slice or the tree. d is chunked only if src is and d is a list
// or a list value; a node of another shape gets the elements of a chunked src as a new flat slice,
// as MaterializeElems makes it with shift.
func (d *Data[N]) InitElemsOf(src *Data[N], shift Shifter[N]) {
	if !src.chunked {
		d.children = src.children
		return
	}
	d.initChunkedOf(src, shift)
}

// initChunkedOf is InitElemsOf for a chunked src. It is not inlined, which keeps InitElemsOf small
// enough to be inlined.
//
//go:noinline
func (d *Data[N]) initChunkedOf(src *Data[N], shift Shifter[N]) {
	if s := ShapeOfKind(d.Kind, d.Terminal); s == ShapeList || s == ShapeListValue {
		d.Box, d.chunked = src.Box, true
		return
	}
	d.children = src.MaterializeElems(shift)
}

// AppendElems appends the elements of d to dst in order, as MaterializeElems makes them with
// shift.
func (d *Data[N]) AppendElems(dst []*N, shift Shifter[N]) []*N {
	if !d.chunked {
		return append(dst, d.children...)
	}
	return d.chunkedAppend(dst, shift)
}

// SetElem makes x, at distance 0 from d, the element i of d: in place if the elements are flat,
// and by a new path in the tree if d is a chunked list, whose chunks other lists may share, where
// shift makes the shift of x under the distance of the path. It panics if i is out of the range
// [0, Len()).
func (d *Data[N]) SetElem(i int, x *N, shift Shifter[N]) {
	if !d.chunked {
		d.children[i] = x
		return
	}
	d.chunkedSet(i, x, shift)
}

//go:noinline
func (d *Data[N]) chunkedSet(i int, x *N, shift Shifter[N]) {
	d.Box = d.Chunked().With(i, x, shift)
}
