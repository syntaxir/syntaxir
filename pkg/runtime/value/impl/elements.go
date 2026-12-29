package valueimpl

import (
	"iter"
	"unsafe"
)

// The elements of a tuple or list value are flat, an array that the payload of the node holds, or,
// for a list or a list value, chunked: a Chunked that the payload holds, as its form records. These methods
// read both forms. An empty list is flat. Every node that is not a tuple or a list has no elements.
//
// The methods that every reader calls keep the flat case to a test of the form, with no call, so
// that they are inlined, also as the instantiation for the shape of a node type that a caller
// outside this package reaches; the chunked case is a field of the tree (Len) or a function of its
// own, as a call counts against the inlining budget of the method and of its callers.
//
// A chunked list carries distances on its entries (Chunked), so the readers return an element with
// the distance of its path, which is 0 for a flat list, and the methods that copy elements into a
// slice or a path take the Shifter that makes the shifts of elements under a distance.

// Chunked returns the tree of the elements of d if d is a chunked list or list value, and nil
// otherwise.
func (d *Data[N]) Chunked() *Chunked[*N] {
	if d.form() != formChunked {
		return nil
	}
	return (*Chunked[*N])(d.payload())
}

// IsBox reports whether d is a box node holding a value.
func (d *Data[N]) IsBox() bool { return d.form() == formBox }

// flat returns the flat elements of d, and nil if d holds none or a chunked list.
func (d *Data[N]) flat() []*N {
	p := d.p
	if d.flags&flagSide != 0 {
		p = (*Side)(p).p
	}
	if d.flags&formMask != formElems {
		return nil
	}
	return unsafe.Slice((**N)(p), d.n)
}

// Len returns the number of the elements of d.
func (d *Data[N]) Len() int {
	if f := d.flags & formMask; f == formElems || f == formChunked {
		return int(d.n)
	}
	return 0
}

// Elem returns the element i of d and the distance of its path. It panics if i is out of the range [0, Len()).
func (d *Data[N]) Elem(i int) (*N, int32) {
	if d.form() != formChunked {
		return d.flat()[i], 0
	}
	return d.chunkedElem(i)
}

//go:noinline
func (d *Data[N]) chunkedElem(i int) (*N, int32) { return d.Chunked().Elem(i) }

// ElemReader reads the elements of a node by index, each at its distance, without materializing them: in
// amortized constant time for each element when they are read in order, either way (Finger). Making one
// allocates nothing.
type ElemReader[N any] struct {
	d    *Data[N]
	dist int32
	f    Finger[*N] // of a chunked list
}

// ReaderAt returns a reader of the elements of d, a node reached at the distance dist.
func (d *Data[N]) ReaderAt(dist int32) ElemReader[N] {
	if d.form() != formChunked {
		return ElemReader[N]{d: d, dist: dist}
	}
	return ElemReader[N]{d: d, dist: dist, f: d.Chunked().Finger()}
}

// Len returns the number of elements.
func (r *ElemReader[N]) Len() int { return r.d.Len() }

// At returns the element i and its distance. It panics if i is out of the range [0, Len()).
func (r *ElemReader[N]) At(i int) (*N, int32) {
	if r.f.c == nil {
		return r.d.flat()[i], r.dist
	}
	e, dist := r.f.At(i)
	return e, r.dist + dist
}

// AppendTo appends every element to dst, as AppendElemsAt does.
func (r *ElemReader[N]) AppendTo(dst []*N, shift Shifter[*N]) []*N {
	return r.d.AppendElemsAt(dst, r.dist, shift)
}

// All returns the elements of d in order, with the index of each and the distance of its path: a chunked list in constant time
// per element, where Elem takes time logarithmic in its length for each.
func (d *Data[N]) All() iter.Seq2[int, Ref[*N]] {
	if d.form() == formChunked {
		return d.chunkedAll()
	}
	children := d.flat()
	return func(yield func(int, Ref[*N]) bool) {
		for i, c := range children {
			if !yield(i, Ref[*N]{Node: c}) {
				return
			}
		}
	}
}

//go:noinline
func (d *Data[N]) chunkedAll() iter.Seq2[int, Ref[*N]] { return d.Chunked().All() }

// Backward returns the elements of d from the last to the first, with the index of each.
func (d *Data[N]) Backward() iter.Seq2[int, Ref[*N]] {
	if d.form() == formChunked {
		return d.chunkedBackward()
	}
	children := d.flat()
	return func(yield func(int, Ref[*N]) bool) {
		for i := len(children) - 1; i >= 0; i-- {
			if !yield(i, Ref[*N]{Node: children[i]}) {
				return
			}
		}
	}
}

//go:noinline
func (d *Data[N]) chunkedBackward() iter.Seq2[int, Ref[*N]] { return d.Chunked().Backward() }

// Cursor returns a cursor at the first element of d, which reads a flat or a chunked list alike.
func (d *Data[N]) Cursor() ElemCursor[*N] {
	if d.form() != formChunked {
		return ElemCursor[*N]{leaf: d.flat()}
	}
	return d.Chunked().Cursor()
}

// Flat returns the elements of d and true if they are flat, and nil and false if d is a chunked
// list. The slice is the node's own, for code that builds or moves the node's elements in place;
// it has no room beyond its length.
func (d *Data[N]) Flat() ([]*N, bool) {
	p := d.p
	if d.flags&flagSide != 0 {
		p = (*Side)(p).p
	}
	switch d.flags & formMask {
	case formElems:
		return unsafe.Slice((**N)(p), d.n), true
	case formChunked:
		return nil, false
	}
	return nil, true
}

// First returns the first element of d, or nil when d holds no elements, and true, when d holds its
// elements, if any, in itself. It returns nil and false when it cannot tell from d alone: for a
// chunked list, a side record, or a shift object, whose elements Elem reads. It decides by the form
// of the payload only, so that the readers of one element inline it.
func (d *Data[N]) First() (*N, bool) {
	switch f := d.flags & payloadMask; {
	case f == formElems && d.n != 0:
		return *(**N)(d.p), true
	case f == formChunked || f == formTarget || f&flagSide != 0:
		return nil, false
	}
	return nil, true
}

// MaterializeElems returns the elements of d as a slice: the node's own if they are flat, and a
// new slice, built in time proportional to the length, if d is a chunked list, where an element
// under a distance is the shift that shift makes of it.
func (d *Data[N]) MaterializeElems(shift Shifter[*N]) []*N {
	if d.form() != formChunked {
		return d.flat()
	}
	return d.chunkedAppend(nil, shift)
}

// MaterializeElemsAt is MaterializeElems for d reached at the distance dist: each element is the
// shift that shift makes of it under dist plus the distance its list places it at. At a distance
// other than 0 the slice is new.
func (d *Data[N]) MaterializeElemsAt(dist int32, shift Shifter[*N]) []*N {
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
func (d *Data[N]) AppendElemsAt(dst []*N, dist int32, shift Shifter[*N]) []*N {
	if dist == 0 {
		return d.AppendElems(dst, shift)
	}
	if d.form() == formChunked {
		return d.chunkedAppendAt(dst, dist, shift)
	}
	for _, c := range d.flat() {
		dst = append(dst, shift(c, dist))
	}
	return dst
}

//go:noinline
func (d *Data[N]) chunkedAppendAt(dst []*N, dist int32, shift Shifter[*N]) []*N {
	return d.Chunked().AppendToAt(dst, dist, shift)
}

//go:noinline
func (d *Data[N]) chunkedAppend(dst []*N, shift Shifter[*N]) []*N {
	c := d.Chunked()
	if dst == nil {
		dst = make([]*N, 0, c.Len())
	}
	return c.AppendTo(dst, shift)
}

// SetElems makes elems the flat elements of d, replacing those it held. It panics if elems has
// more than MaxLen elements.
func (d *Data[N]) SetElems(elems []*N) {
	checkLen(len(elems))
	d.setPayload(formElems, unsafe.Pointer(unsafe.SliceData(elems)), uint32(len(elems)), 0)
}

// SetChunked makes c the elements of the list or list value d, replacing those it held. An empty
// c makes them flat and empty. It panics if d is not a list or a list value, or if c has more than
// MaxLen elements.
func (d *Data[N]) SetChunked(c *Chunked[*N]) {
	if s := ShapeOfKind(d.kind, d.Terminal()); s != ShapeList && s != ShapeListValue {
		panic("valueimpl: a chunked list in a node that is not a list")
	}
	if c.Len() == 0 {
		d.setPayload(formNone, nil, 0, 0)
		return
	}
	checkLen(c.Len())
	d.setPayload(formChunked, unsafe.Pointer(c), uint32(c.Len()), 0)
}

// InitElems makes elems the flat elements of d, a node being built that holds no payload: NewData
// made it, and nothing has set a payload or fields since. A node that also takes fields takes them
// after its elements (SetFieldsIn). It is the constructor of the parsers' hot paths, which build
// every tuple and list this way, so it does not test the contract; any other node goes through
// SetElems. It panics if elems has more than MaxLen elements, as SetElems does.
func (d *Data[N]) InitElems(elems []*N) {
	if uint64(len(elems)) > MaxLen {
		panic(LengthError(len(elems)))
	}
	d.p, d.n = unsafe.Pointer(unsafe.SliceData(elems)), uint32(len(elems))
	d.flags |= formElems
}

// WithElems returns d with elems as its flat elements, for building a node in one expression, as
// SetElems sets them: fields that d holds stay.
func (d Data[N]) WithElems(elems []*N) Data[N] {
	d.SetElems(elems)
	return d
}

// InitElemsOf gives d, which holds no payload (a node being built), the elements of src in the
// form src holds them, sharing the slice or the tree. d is chunked only if src is and d is a list
// or a list value; a node of another shape gets the elements of a chunked src as a new flat slice,
// as MaterializeElems makes it with shift.
func (d *Data[N]) InitElemsOf(src *Data[N], shift Shifter[*N]) {
	if src.form() != formChunked {
		d.InitElems(src.flat())
		return
	}
	d.initChunkedOf(src, shift)
}

// initChunkedOf is InitElemsOf for a chunked src. It is not inlined, which keeps InitElemsOf small
// enough to be inlined.
//
//go:noinline
func (d *Data[N]) initChunkedOf(src *Data[N], shift Shifter[*N]) {
	if s := ShapeOfKind(d.kind, d.Terminal()); s == ShapeList || s == ShapeListValue {
		d.setPayload(formChunked, src.payload(), src.n, 0)
		return
	}
	d.InitElems(src.MaterializeElems(shift))
}

// AppendElems appends the elements of d to dst in order, as MaterializeElems makes them with
// shift.
func (d *Data[N]) AppendElems(dst []*N, shift Shifter[*N]) []*N {
	if d.form() != formChunked {
		return append(dst, d.flat()...)
	}
	return d.chunkedAppend(dst, shift)
}

// SetElem makes x, at distance 0 from d, the element i of d: in place if the elements are flat,
// and by a new path in the tree if d is a chunked list, whose chunks other lists may share, where
// shift makes the shift of x under the distance of the path. It panics if i is out of the range
// [0, Len()).
func (d *Data[N]) SetElem(i int, x *N, shift Shifter[*N]) {
	if d.form() != formChunked {
		d.flat()[i] = x
		return
	}
	d.chunkedSet(i, x, shift)
}

//go:noinline
func (d *Data[N]) chunkedSet(i int, x *N, shift Shifter[*N]) {
	d.setPayload(formChunked, unsafe.Pointer(d.Chunked().With(i, x, shift)), d.n, 0)
}
