package valueimpl

import (
	"iter"
	"math"
	"sync/atomic"
	"unsafe"
)

// Data is the representation of a node. N is Node, which holds a Data as its only field, so that a
// *Node converts to a *Data[Node] and back.
//
// A node holds one payload in p and n, whose form its flags record (Flags): a string, flat
// elements, fields, the tree of a chunked list, a box cell, a long string, or the target of a shift
// object. A node that holds a payload and captures, or fields beside a payload of another form,
// keeps both in a side record (Side), which p points to. Every reader of the payload decides by the
// form alone, never by the kind or the shape, because the kind is rewritten after a node is built
// and the payload is not.
type Data[N any] struct {
	// p is the payload, in the form of the flags; with flagSide, the side record that holds it.
	p unsafe.Pointer
	// kind holds the type and rule names (Type, Rule). Nodes share it: names are interned.
	kind *Kind
	// n is the length of the payload: the bytes of a string, the number of elements, flat or
	// chunked, or of fields. It is 0 for the other forms.
	n uint32
	// Start and End are the range in the input, in the parse's position unit (End is exclusive).
	Start, End int32
	// spare is the capacity of the field array of the payload beyond n, saturated at
	// math.MaxUint16, so that a struct built with room for its fields is appended to in place by
	// SetField, as its slice was before. A capacity beyond it is not lost to the array, only to the
	// node. It is 0 for the other forms.
	spare uint16
	// flags are the flags of the node, the form of its payload and the side bit (Flags).
	flags Flags
}

// Flags is the flags byte of a node. Its bits, from the lowest:
//
//	bit 0     FlagFresh     the node is fresh (Data.Fresh)
//	bit 1     FlagTerminal  the node is a terminal (Data.Terminal)
//	bit 2     FlagLabeled   the node's captures are output (Data.Labeled)
//	bits 3-5  the form of the payload (formMask): formNone, formText, formElems, formFields,
//	          formChunked, formBox, formLong or formTarget
//	bit 6     flagSide      p is a side record, which holds the payload and the fields
//
// NewData and NewString take the first three, which the accessors read and write; the form and
// the side bit belong to the setters of the payload.
type Flags uint8

const (
	FlagFresh    Flags = 1 << iota // the node is fresh (Data.Fresh)
	FlagTerminal                   // the node is a terminal (Data.Terminal)
	FlagLabeled                    // the node's captures are output (Data.Labeled)
)

// The forms of the payload and the side bit (Flags).
const (
	formShift = 3 // the position of the form in the flags byte

	formMask    Flags = 7 << formShift
	formNone    Flags = 0 << formShift // no payload: p is nil and n 0
	formText    Flags = 1 << formShift // a string: p its bytes, n their number
	formElems   Flags = 2 << formShift // flat elements: p the first, n their number
	formFields  Flags = 3 << formShift // fields: p the first, n their number
	formChunked Flags = 4 << formShift // a chunked list: p the *Chunked[N], n its length
	formBox     Flags = 5 << formShift // a box: p a *any cell that holds a non-nil value
	formLong    Flags = 6 << formShift // a string of 2^32 bytes or more: p a *string
	formTarget  Flags = 7 << formShift // a shift object: p the stored node it targets

	flagSide Flags = 1 << 6

	// payloadMask is the form with the side bit: a node whose flags under it are a form holds that
	// payload in p itself.
	payloadMask = formMask | flagSide
)

// FlagIf returns f if cond holds, and no flag otherwise.
func FlagIf(cond bool, f Flags) Flags {
	if cond {
		return f
	}
	return 0
}

// Side is the side record of a node that holds both a payload and fields: the payload, in the
// form of the node's flags, with its length kept in the node, and the fields. It is 24 bytes. A
// side record is never changed once a node points to it, because a copy of the node's data shares
// it: a setter that changes either part makes a new one.
type Side struct {
	p      unsafe.Pointer // the payload
	fields unsafe.Pointer // the first field
	fn     uint32         // the number of fields
	fcap   uint32         // the capacity of the field array
}

// A SideAlloc allocates the side records of a parse (Data.SetFieldsIn), which the parse counts.
type SideAlloc interface {
	NewSide() *Side
}

// The counters of the storage that the representation makes outside the allocators of a parse:
// side records without a SideAlloc, box cells, long-string records, and field lists that SetField
// reallocates because they have no room left. Tests read them (Counters).
var (
	heapSides   atomic.Uint64
	boxCells    atomic.Uint64
	longStrings atomic.Uint64
	fieldGrowth atomic.Uint64
)

// RepresentationCounters are the counts of storage that nodes made outside the allocators of a
// parse (Counters).
type RepresentationCounters struct {
	HeapSides, BoxCells, LongStrings, FieldGrowth uint64
}

// Counters returns the counts, process-wide, of side records allocated without a SideAlloc, box
// cells, long-string records and field lists that SetField grew by reallocating.
func Counters() RepresentationCounters {
	return RepresentationCounters{heapSides.Load(), boxCells.Load(), longStrings.Load(), fieldGrowth.Load()}
}

// NewData returns the data of a node of kind k with the range [start, end) and the flags f, with no
// payload.
func NewData(k *Kind, start, end int32, f Flags) Data[Node] {
	return Data[Node]{kind: k, Start: start, End: end, flags: f}
}

// NewString returns the data of a string node of kind k with the range [start, end), the text s and
// the flags f. s is text of the input or of the grammar, which the input limit keeps below 2^31
// bytes; a string that an action builds, which can be longer, goes through SetText (WithText).
func NewString(k *Kind, start, end int32, s string, f Flags) Data[Node] {
	return Data[Node]{p: unsafe.Pointer(unsafe.StringData(s)), kind: k, n: uint32(len(s)), Start: start, End: end, flags: f | formText}
}

// NewElems returns the data of a tuple or list node of kind k with the range [start, end), the flat
// elements elems and the flags f.
func NewElems(k *Kind, start, end int32, elems []*Node, f Flags) Data[Node] {
	return Data[Node]{p: unsafe.Pointer(unsafe.SliceData(elems)), kind: k, n: uint32(len(elems)), Start: start, End: end, flags: f | formElems}
}

// payload returns the payload of d, from its side record if it has one.
func (d *Data[N]) payload() unsafe.Pointer {
	if d.flags&flagSide != 0 {
		return (*Side)(d.p).p
	}
	return d.p
}

// form returns the form of the payload of d.
func (d *Data[N]) form() Flags { return d.flags & formMask }

// WithText returns d with the text s.
func (d Data[N]) WithText(s string) Data[N] {
	d.SetText(s)
	return d
}

// WithFields returns d with the fields fs, as SetFields sets them; a node being built that holds no
// payload (NewData) takes them in place.
func (d Data[N]) WithFields(fs Fields) Data[N] {
	if d.flags&payloadMask != formNone {
		d.SetFields(fs)
		return d
	}
	d.p, d.n, d.spare = unsafe.Pointer(unsafe.SliceData(fs)), uint32(len(fs)), spareOf(len(fs), cap(fs))
	d.flags |= formFields
	return d
}

// WithBox returns d with the box value v.
func (d Data[N]) WithBox(v any) Data[N] {
	d.SetBox(v)
	return d
}

// Kind returns the kind of the node: its type and rule names.
func (d *Data[N]) Kind() *Kind { return d.kind }

// SetKind sets the kind of the node to k.
func (d *Data[N]) SetKind(k *Kind) { d.kind = k }

// Text returns the string value of a string node, and "" for a node that holds no string.
func (d *Data[N]) Text() string {
	p := d.p
	if d.flags&flagSide != 0 {
		p = (*Side)(p).p
	}
	switch d.flags & formMask {
	case formText:
		return unsafe.String((*byte)(p), d.n)
	case formLong:
		return *(*string)(p)
	}
	return ""
}

// SetText sets the string value of a string node to s.
func (d *Data[N]) SetText(s string) {
	if uint64(len(s)) > math.MaxUint32 {
		cell := new(string)
		*cell = s
		longStrings.Add(1)
		d.setPayload(formLong, unsafe.Pointer(cell), 0, 0)
		return
	}
	d.setPayload(formText, unsafe.Pointer(unsafe.StringData(s)), uint32(len(s)), 0)
}

// fields returns the struct fields and captures of the node, as the node holds them. A caller
// may write the values in place; the slice has no room beyond its length.
func (d *Data[N]) fields() Fields {
	if d.flags&payloadMask == formFields {
		return unsafe.Slice((*NodeField)(d.p), d.n)
	}
	if d.flags&flagSide == 0 {
		return nil
	}
	s := (*Side)(d.p)
	return unsafe.Slice((*NodeField)(s.fields), s.fn)
}

// HasFields reports whether the node holds a field list, which may be empty: a struct or a node
// with captures. A node without one reads as having no fields, as one with an empty list does.
func (d *Data[N]) HasFields() bool { return d.fields() != nil }

// NumFields returns the number of fields of the node.
func (d *Data[N]) NumFields() int { return len(d.fields()) }

// FieldAt returns the field i of the node, in the order the fields were written.
func (d *Data[N]) FieldAt(i int) NodeField { return d.fields()[i] }

// SetFieldValueAt sets the value of the field i of the node to v.
func (d *Data[N]) SetFieldValueAt(i int, v any) { d.fields()[i].Value = v }

// FieldIndex returns the index of the field name of the node, or -1 if it has none.
func (d *Data[N]) FieldIndex(name string) int {
	fs := d.fields()
	for i := range fs {
		if fs[i].Name == name {
			return i
		}
	}
	return -1
}

// FieldValue returns the value of the field name of the node.
func (d *Data[N]) FieldValue(name string) (any, bool) { return d.fields().Get(name) }

// AllFields returns the fields of the node in the order they were written.
func (d *Data[N]) AllFields() iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		for _, f := range d.fields() {
			if !yield(f.Name, f.Value) {
				return
			}
		}
	}
}

// AppendFields appends the fields of the node to dst in the order they were written and returns
// the result: a copy that the node does not share.
func (d *Data[N]) AppendFields(dst Fields) Fields {
	fs := d.fields()
	if dst == nil && fs != nil {
		dst = make(Fields, 0, len(fs)) // an empty list stays a list
	}
	return append(dst, fs...)
}

// SortedFields returns a copy of the fields of the node sorted by name.
func (d *Data[N]) SortedFields() Fields { return d.fields().Sorted() }

// fieldsCap is Fields with the capacity of the field array that the node keeps.
func (d *Data[N]) fieldsCap() Fields {
	if d.flags&payloadMask == formFields {
		return unsafe.Slice((*NodeField)(d.p), int(d.n)+int(d.spare))[:d.n]
	}
	if d.flags&flagSide == 0 {
		return nil
	}
	return d.sideFields()
}

// sideFields returns the fields of the side record of d, with the capacity of their array.
func (d *Data[N]) sideFields() Fields {
	s := (*Side)(d.p)
	return unsafe.Slice((*NodeField)(s.fields), s.fcap)[:s.fn]
}

// SetFields sets the fields and captures of the node to fs. A node whose payload is of another
// form keeps it, and the fields go to a side record from the heap (SetFieldsIn).
func (d *Data[N]) SetFields(fs Fields) { d.SetFieldsIn(fs, nil) }

// SetFieldsIn is SetFields with a side record from a if the node needs one, and from the heap if a
// is nil.
func (d *Data[N]) SetFieldsIn(fs Fields, a SideAlloc) {
	form := d.form()
	if d.flags&flagSide == 0 && (form == formNone || form == formFields || d.emptyPayload()) {
		if fs == nil {
			d.p, d.n, d.spare, d.flags = nil, 0, 0, d.flags&^formMask
			return
		}
		d.p, d.n, d.spare = unsafe.Pointer(unsafe.SliceData(fs)), uint32(len(fs)), spareOf(len(fs), cap(fs))
		d.flags = d.flags&^formMask | formFields
		return
	}
	if fs == nil {
		if d.flags&flagSide != 0 {
			d.p = (*Side)(d.p).p
			d.flags &^= flagSide
		}
		return
	}
	s := newSide(a)
	s.p = d.payload()
	s.fields, s.fn, s.fcap = unsafe.Pointer(unsafe.SliceData(fs)), uint32(len(fs)), uint32(cap(fs))
	d.p = unsafe.Pointer(s)
	d.flags |= flagSide
}

// emptyPayload reports that the payload of d is an empty string or an empty list of elements,
// which read as no payload.
func (d *Data[N]) emptyPayload() bool {
	f := d.form()
	return (f == formText || f == formElems) && d.n == 0
}

func newSide(a SideAlloc) *Side {
	if a != nil {
		return a.NewSide()
	}
	heapSides.Add(1)
	return new(Side)
}

// spareOf returns the spare capacity of an array of length n and capacity c, as a node keeps it.
func spareOf(n, c int) uint16 {
	return uint16(min(c-n, math.MaxUint16))
}

// SetField sets the field name of the node to v, adding it if absent (SetField). A list without
// room left grows by reallocating, which Counters counts.
func (d *Data[N]) SetField(name string, v any) {
	fs := d.fieldsCap()
	for i := range fs {
		if fs[i].Name == name {
			fs[i].Value = v
			return
		}
	}
	setFieldIn(&fs, name, v)
	d.SetFields(fs)
}

// AttachFields sets the field names[i] of d to vals[i] for each vals[i] that is not nil, as SetField
// does, in one change of the node: room is the list that a node without fields takes, empty with
// capacity for the names, and a allocates the side record if the node needs one. A parse attaches
// the captures of a rule this way.
func (d *Data[N]) AttachFields(names []string, vals []*N, room Fields, a SideAlloc) {
	fs := d.fieldsCap()
	if fs == nil {
		fs = room
	}
	for i, name := range names {
		if vals[i] != nil {
			setFieldIn(&fs, name, vals[i])
		}
	}
	d.SetFieldsIn(fs, a)
}

// setFieldIn is SetField on the list fs, which Counters counts when it grows by reallocating.
func setFieldIn(fs *Fields, name string, v any) {
	for i := range *fs {
		if (*fs)[i].Name == name {
			(*fs)[i].Value = v
			return
		}
	}
	if len(*fs) == cap(*fs) {
		fieldGrowth.Add(1)
	}
	*fs = append(*fs, NodeField{name, v})
}

// Box returns the value of a box node, the value of an action that is not a node, and nil for any
// other node.
func (d *Data[N]) Box() any {
	p := d.p
	if d.flags&flagSide != 0 {
		p = (*Side)(p).p
	}
	if d.flags&formMask != formBox {
		return nil
	}
	return *(*any)(p)
}

// SetBox sets the value of a box node to v. A nil v holds no box: it takes the box or the chunked
// list that the node held, and keeps any other payload.
func (d *Data[N]) SetBox(v any) {
	if v == nil {
		if f := d.form(); f == formBox || f == formChunked {
			d.setPayload(formNone, nil, 0, 0)
		}
		return
	}
	cell := new(any)
	*cell = v
	boxCells.Add(1)
	d.setPayload(formBox, unsafe.Pointer(cell), 0, 0)
}

// setPayload makes p, n and spare the payload of d in the form f, keeping its fields. A node that
// holds fields as its payload moves them to a side record; a side record is replaced, never
// changed. An empty string or empty elements take only a payload that they replace (replaceable)
// and leave any other: they are no payload. Replacing a payload that is not empty by one of
// another form that does not replace it panics: a node holds one payload.
func (d *Data[N]) setPayload(f Flags, p unsafe.Pointer, n uint32, spare uint16) {
	old := d.form()
	if (f == formText || f == formElems) && n == 0 {
		if old != f && !replaceable(old, f) {
			return
		}
		f, p, spare = formNone, nil, 0
	} else if old != f && old != formNone && old != formFields && !d.emptyPayload() && !replaceable(old, f) {
		panic("valueimpl: a node holds one payload")
	}
	var fs Fields
	switch {
	case d.flags&flagSide != 0:
		fs = d.sideFields()
	case old == formFields:
		fs = d.fieldsCap()
	}
	d.flags &^= payloadMask
	d.p, d.n, d.spare = p, n, spare
	d.flags |= f
	if fs != nil {
		if f == formNone {
			d.p, d.n, d.spare = unsafe.Pointer(unsafe.SliceData(fs)), uint32(len(fs)), spareOf(len(fs), cap(fs))
			d.flags = d.flags&^formMask | formFields
			return
		}
		s := newSide(nil)
		s.p = p
		s.fields, s.fn, s.fcap = unsafe.Pointer(unsafe.SliceData(fs)), uint32(len(fs)), uint32(cap(fs))
		d.p = unsafe.Pointer(s)
		d.flags |= flagSide
	}
}

// replaceable reports whether a payload of the form old gives way to one of the form f, or to no
// payload when f is formNone: a string to a string in either form, and a list to a list in either
// form or to none, as a list holds its elements flat or chunked. A box takes the place of a chunked
// list and back, and gives way to none; flat elements and a box do not replace each other.
func replaceable(old, f Flags) bool {
	switch old {
	case formText, formLong:
		return f == formText || f == formLong
	case formElems:
		return f == formElems || f == formChunked || f == formNone
	case formChunked:
		return f == formElems || f == formChunked || f == formBox || f == formNone
	case formBox:
		return f == formBox || f == formChunked || f == formNone
	}
	return false
}

// Fresh reports that the node was created in the rule body currently being evaluated and has not
// yet been returned to any rule. That rule may freely modify a fresh node.
func (d *Data[N]) Fresh() bool { return d.flags&FlagFresh != 0 }

// SetFresh sets whether the node is fresh.
func (d *Data[N]) SetFresh(b bool) { d.flags = d.flags&^FlagFresh | FlagIf(b, FlagFresh) }

// Terminal reports that the node is a terminal.
func (d *Data[N]) Terminal() bool { return d.flags&FlagTerminal != 0 }

// SetTerminal sets whether the node is a terminal.
func (d *Data[N]) SetTerminal(b bool) { d.flags = d.flags&^FlagTerminal | FlagIf(b, FlagTerminal) }

// Labeled reports that the captures in the fields are output (source information was requested).
func (d *Data[N]) Labeled() bool { return d.flags&FlagLabeled != 0 }

// SetLabeled sets whether the captures in the fields are output.
func (d *Data[N]) SetLabeled(b bool) { d.flags = d.flags&^FlagLabeled | FlagIf(b, FlagLabeled) }
