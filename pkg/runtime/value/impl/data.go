package valueimpl

import (
	"fmt"
	"iter"
	"math"
	"sort"
	"sync/atomic"
	"unsafe"
)

// Data is the representation of a node. N is Node, which holds a Data as its only field, so that a
// *Node converts to a *Data[Node] and back.
//
// A node holds one payload in p and n, whose form its flags record (Flags): a string, flat
// elements, fields, the tree of a chunked list, a box cell, or the target of a shift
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
//	bit 0     FlagFresh     its rule or operand line owns the node (Data.Fresh)
//	bit 1     FlagTerminal  the node is a terminal (Data.Terminal)
//	bit 2     FlagLabeled   the node's captures are output (Data.Labeled)
//	bits 3-5  the form of the payload (formMask): formNone, formText, formElems, formFields,
//	          formChunked, formBox or formTarget; the code 6 is unused
//	bit 6     flagSide      p is a side record, which holds the payload and the fields
//	bit 7     flagValues    with formFields and no side record: p holds the values of the fields
//	                        only, which the kind's layout names (Data.WithValues)
//
// NewData and NewString take the first three, which the accessors read and write; the form and
// the side bit belong to the setters of the payload.
type Flags uint8

const (
	FlagFresh    Flags = 1 << iota // its rule or operand line owns the node (Data.Fresh)
	FlagTerminal                   // the node is a terminal (Data.Terminal)
	FlagLabeled                    // the node's captures are output (Data.Labeled)
)

// The forms of the payload, the side bit and the values bit (Flags).
const (
	formShift = 3 // the position of the form in the flags byte

	formMask    Flags = 7 << formShift
	formNone    Flags = 0 << formShift // no payload: p is nil and n 0
	formText    Flags = 1 << formShift // a string: p its bytes, n their number
	formElems   Flags = 2 << formShift // flat elements: p the first, n their number
	formFields  Flags = 3 << formShift // fields: p the first, n their number
	formChunked Flags = 4 << formShift // a chunked list: p the *Chunked[N], n its length
	formBox     Flags = 5 << formShift // a box: p a *any cell that holds a non-nil value
	formTarget  Flags = 7 << formShift // a shift object: p the stored node it targets

	flagSide Flags = 1 << 6

	// flagValues marks fields held as values only, in the order of the kind's layout. It is set only
	// with formFields and without flagSide, so the readers of the payload, which look at the form
	// and the side bit, read it as fields.
	flagValues Flags = 1 << 7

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
// side records without a SideAlloc, box cells, and field lists that SetField reallocates because
// they have no room left. Tests read them (Counters).
var (
	heapSides       atomic.Uint64
	boxCells        atomic.Uint64
	fieldGrowth     atomic.Uint64
	valuesConverted atomic.Uint64
)

// RepresentationCounters are the counts of storage that nodes made outside the allocators of a
// parse (Counters).
type RepresentationCounters struct {
	HeapSides, BoxCells, FieldGrowth, ValuesConverted uint64
}

// Counters returns the counts, process-wide, of side records allocated without a SideAlloc, box
// cells, field lists that SetField grew by reallocating, and structs held as
// values only that a write converted to pairs.
func Counters() RepresentationCounters {
	return RepresentationCounters{heapSides.Load(), boxCells.Load(), fieldGrowth.Load(), valuesConverted.Load()}
}

// StorageCounts are the counts of the storage that the nodes of one parse took outside its slabs, as
// the parser state and the library count them: side records (SideAlloc), cells of boxes of non-nil
// values, field lists that grew by reallocating, and structs held as values only that a write
// converted to pairs (FieldWrites), with FieldMemory the bytes that Memory counts for the lists of
// the last two: each grown list by its capacity and each list of pairs of a conversion by its
// size. The engines and the generated parsers report them to tests, which compare them between
// the two.
type StorageCounts struct {
	SideRecords, BoxCells, FieldGrowth, ValuesConverted int
	FieldMemory                                         uint64
}

// NewData returns the data of a node of kind k with the range [start, end) and the flags f, with no
// payload.
func NewData(k *Kind, start, end int32, f Flags) Data[Node] {
	return Data[Node]{kind: k, Start: start, End: end, flags: f}
}

// NewString returns the data of a string node of kind k with the range [start, end), the text s and
// the flags f. It panics if s has more than MaxLen bytes.
func NewString(k *Kind, start, end int32, s string, f Flags) Data[Node] {
	if uint64(len(s)) > MaxLen {
		panic(LengthError(len(s)))
	}
	return Data[Node]{p: unsafe.Pointer(unsafe.StringData(s)), kind: k, n: uint32(len(s)), Start: start, End: end, flags: f | formText}
}

// NewElems returns the data of a tuple or list node of kind k with the range [start, end), the flat
// elements elems and the flags f. It panics if elems has more than MaxLen elements.
func NewElems(k *Kind, start, end int32, elems []*Node, f Flags) Data[Node] {
	if uint64(len(elems)) > MaxLen {
		panic(LengthError(len(elems)))
	}
	return Data[Node]{p: unsafe.Pointer(unsafe.SliceData(elems)), kind: k, n: uint32(len(elems)), Start: start, End: end, flags: f | formElems}
}

// MaxLen is the most that the length field of a node holds, 2^32−1: the limit on the bytes of the
// text of a string node and on the elements and the values that a node holds. The text of a string
// node is input text, which the input limit keeps below 2^31 bytes, or text that a node-building
// helper sets; a string that an action builds is a value, not the text of a string node. A list of
// more elements would take 32 GiB of pointers. The values of a struct follow the names of its
// layout, and its fields are names of the grammar, so both stay far below it.
const MaxLen = math.MaxUint32

// checkLen panics with a LengthError if a payload of n bytes of text, elements or values is more
// than a node holds (MaxLen).
func checkLen(n int) {
	if uint64(n) > MaxLen {
		panic(LengthError(n))
	}
}

// LengthError is the panic of a constructor or setter given a payload longer than MaxLen: the
// length that it refused, in bytes of text, elements or values as the constructor or setter takes
// them. It is an integer so that the check stays small enough for the constructors of the parsers'
// hot paths (NewString, NewElems, InitElems) to inline.
type LengthError int

func (e LengthError) Error() string {
	return fmt.Sprintf("valueimpl: a payload of length %d is more than a node holds, 2^32-1", int(e))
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

// SetKind sets the kind of the node to k. A node that holds values only keeps its layout, which
// names them: it takes the kind of k's names with the layout, or, for nil or a reserved kind, which
// has no layout, converts to pairs. A node with pairs takes k's names without a layout.
func (d *Data[N]) SetKind(k *Kind) {
	if d.flags&flagValues == 0 && k.noLayout() {
		d.kind = k
		return
	}
	d.setKindSlow(k)
}

// SetPlainKind sets the kind of a node that holds no values only to k, a kind without a layout,
// such as the named node type that a string, tuple or list node is converted to. It is SetKind
// where neither side has a layout, small enough to inline into such a conversion, and it panics
// where one has.
func (d *Data[N]) SetPlainKind(k *Kind) {
	if d.flags&flagValues != 0 || !k.noLayout() {
		panic("valueimpl: SetPlainKind with a field layout")
	}
	d.kind = k
}

//go:noinline
func (d *Data[N]) setKindSlow(k *Kind) {
	switch {
	case d.flags&flagValues == 0:
		d.kind = k.Plain()
	case k.Plain() == d.kind.Plain():
	case k == nil || k.Base >= 0:
		// Only Counters counts this conversion: a parse renames a struct to the kind of its rule
		// (RuleKinds.Named), which keeps the layout, and gives it no reserved kind.
		d.toPairs()
		d.kind = k
	default:
		d.kind = k.Plain().WithLayout(d.kind.layout)
	}
}

// Text returns the string value of a string node, and "" for a node that holds no string.
func (d *Data[N]) Text() string {
	p := d.p
	if d.flags&flagSide != 0 {
		p = (*Side)(p).p
	}
	if d.flags&formMask == formText {
		return unsafe.String((*byte)(p), d.n)
	}
	return ""
}

// SetText sets the string value of a string node to s. It panics if s is longer than MaxLen bytes.
func (d *Data[N]) SetText(s string) {
	checkLen(len(s))
	d.setPayload(formText, unsafe.Pointer(unsafe.StringData(s)), uint32(len(s)), 0)
}

// fields returns the struct fields and captures of a node that holds them as pairs of a name and a
// value, as the node holds them, and nil for a node that holds none or holds values only. A caller
// may write the values in place; the slice has no room beyond its length.
func (d *Data[N]) fields() Fields {
	if d.flags&(payloadMask|flagValues) == formFields {
		return unsafe.Slice((*NodeField)(d.p), d.n)
	}
	if d.flags&flagSide == 0 {
		return nil
	}
	s := (*Side)(d.p)
	return unsafe.Slice((*NodeField)(s.fields), s.fn)
}

// values returns the values of a node that holds values only (flagValues), in the order of its
// kind's layout.
func (d *Data[N]) values() []any { return unsafe.Slice((*any)(d.p), d.n) }

// HasFields reports whether the node holds a field list, which may be empty: a struct or a node
// with captures. A node without one reads as having no fields, as one with an empty list does.
func (d *Data[N]) HasFields() bool { return d.flags&flagValues != 0 || d.fields() != nil }

// NumFields returns the number of fields of the node.
func (d *Data[N]) NumFields() int {
	if d.flags&flagValues != 0 {
		return int(d.n)
	}
	return len(d.fields())
}

// FieldAt returns the field i of the node, in the order the fields were written.
func (d *Data[N]) FieldAt(i int) NodeField {
	if d.flags&flagValues != 0 {
		return NodeField{d.kind.layout[i], d.values()[i]}
	}
	return d.fields()[i]
}

// SetFieldValueAt sets the value of the field i of the node to v.
func (d *Data[N]) SetFieldValueAt(i int, v any) {
	if d.flags&flagValues != 0 {
		d.values()[i] = v
		return
	}
	d.fields()[i].Value = v
}

// FieldIndex returns the index of the field name of the node, or -1 if it has none.
func (d *Data[N]) FieldIndex(name string) int {
	if d.flags&flagValues != 0 {
		for i, l := range d.kind.layout[:d.n] {
			if l == name {
				return i
			}
		}
		return -1
	}
	fs := d.fields()
	for i := range fs {
		if fs[i].Name == name {
			return i
		}
	}
	return -1
}

// FieldValue returns the value of the field name of the node.
func (d *Data[N]) FieldValue(name string) (any, bool) {
	if i := d.FieldIndex(name); i >= 0 {
		return d.FieldAt(i).Value, true
	}
	return nil, false
}

// AllFields returns the fields of the node in the order they were written.
func (d *Data[N]) AllFields() iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		for i := range d.NumFields() {
			f := d.FieldAt(i)
			if !yield(f.Name, f.Value) {
				return
			}
		}
	}
}

// AppendFields appends the fields of the node to dst in the order they were written and returns
// the result: a copy that the node does not share.
func (d *Data[N]) AppendFields(dst Fields) Fields {
	if dst == nil && d.HasFields() {
		dst = make(Fields, 0, d.NumFields()) // an empty list stays a list
	}
	if d.flags&flagValues != 0 {
		for i, v := range d.values() {
			dst = append(dst, NodeField{d.kind.layout[i], v})
		}
		return dst
	}
	return append(dst, d.fields()...)
}

// SortedFields returns a copy of the fields of the node sorted by name.
func (d *Data[N]) SortedFields() Fields {
	fs := d.AppendFields(nil)
	sort.Slice(fs, func(i, j int) bool { return fs[i].Name < fs[j].Name })
	return fs
}

// WithValues returns d, which holds no payload and whose kind has a layout (Kind.WithLayout), with
// the values vals of the first len(vals) names of the layout, held without the names: a struct
// built in the order of its layout. A struct whose fields are written in another order, or gain a
// name outside the layout, converts to pairs (SetField). It panics if vals has more than MaxLen
// values.
func (d Data[N]) WithValues(vals []any) Data[N] {
	if d.flags&payloadMask != formNone || d.kind == nil || len(vals) > len(d.kind.layout) {
		panic("valueimpl: values without a layout that names them")
	}
	checkLen(len(vals))
	d.p, d.n, d.spare = unsafe.Pointer(unsafe.SliceData(vals)), uint32(len(vals)), spareOf(len(vals), cap(vals))
	d.flags |= formFields | flagValues
	return d
}

// toPairs converts a node that holds values only to the pairs of its names and values, in their
// order, and gives it the kind of the same names without a layout. It returns the number of pairs
// that the new list has room for, one more than the node holds, so that a parse can count the list
// (FieldWrites). Counters counts it.
//
//go:noinline
func (d *Data[N]) toPairs() (cells int) {
	fs := d.AppendFields(make(Fields, 0, int(d.n)+1))
	valuesConverted.Add(1)
	d.flags &^= flagValues
	d.kind = d.kind.Plain()
	d.p, d.n, d.spare = unsafe.Pointer(unsafe.SliceData(fs)), uint32(len(fs)), spareOf(len(fs), cap(fs))
	return cap(fs)
}

// fieldsCap is fields with the capacity of the field array that the node keeps. A node that holds
// values only converts to pairs first, and pairs is then the room of the list it was converted to
// (toPairs), 0 otherwise.
func (d *Data[N]) fieldsCap() (fs Fields, pairs int) {
	if d.flags&flagValues != 0 {
		pairs = d.toPairs()
	}
	if d.flags&payloadMask == formFields {
		return unsafe.Slice((*NodeField)(d.p), int(d.n)+int(d.spare))[:d.n], pairs
	}
	if d.flags&flagSide == 0 {
		return nil, pairs
	}
	return d.sideFields(), pairs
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
	if d.flags&flagValues != 0 {
		d.flags &^= flagValues
		d.kind = d.kind.Plain()
	}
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

// FieldWrites is the storage that writes of fields made outside the allocators of a parse, which
// the result of SetField and AttachFields reports so that a parse can count its own.
type FieldWrites struct {
	// Grew counts the lists of fields or values that grew by reallocating because they had no room
	// left.
	Grew int
	// GrewPairs is the room, in pairs (NodeField), of the lists of pairs that grew, and GrewValues
	// that, in values (any), of the lists of values that grew: the capacity of each new list.
	GrewPairs, GrewValues int
	// Pairs is the room, in pairs (NodeField), of the list that a node holding values only was
	// converted to because a write left its layout (toPairs); 0 if no node was converted.
	Pairs int
}

// SetField sets the field name of the node to v, adding it if absent (SetField). A list without
// room left grows by reallocating, which Counters counts and the result reports.
//
// A node that holds values only keeps them while the writes follow its layout: a name it holds
// overwrites its value, and the next name of the layout appends one. Any other name converts it to
// pairs (toPairs) before it is set, which Counters counts and the result reports.
func (d *Data[N]) SetField(name string, v any) (w FieldWrites) {
	if d.flags&flagValues != 0 {
		if ok, grown := d.setValue(name, v); ok {
			if grown > 0 {
				w.Grew, w.GrewValues = 1, grown
			}
			return w
		}
	}
	fs, pairs := d.fieldsCap()
	w.Pairs = pairs
	for i := range fs {
		if fs[i].Name == name {
			fs[i].Value = v
			return w
		}
	}
	if grown := setFieldIn(&fs, name, v); grown > 0 {
		w.Grew, w.GrewPairs = 1, grown
	}
	d.SetFields(fs)
	return w
}

// setValue is SetField on a node that holds values only, which reports false for a name that does
// not follow the layout, and the capacity of the new list if the values grew by reallocating, 0 if
// they did not.
func (d *Data[N]) setValue(name string, v any) (ok bool, grown int) {
	layout := d.kind.layout
	for i, l := range layout[:d.n] {
		if l == name {
			d.values()[i] = v
			return true, 0
		}
	}
	if int(d.n) == len(layout) || layout[d.n] != name {
		return false, 0
	}
	vs := unsafe.Slice((*any)(d.p), int(d.n)+int(d.spare))[:d.n]
	grew := len(vs) == cap(vs)
	vs = append(vs, v)
	if grew {
		fieldGrowth.Add(1)
		grown = cap(vs)
	}
	d.p, d.n, d.spare = unsafe.Pointer(unsafe.SliceData(vs)), uint32(len(vs)), spareOf(len(vs), cap(vs))
	return true, grown
}

// AttachFields sets the field names[i] of d to vals[i] for each vals[i] that is not nil, as SetField
// does, in one change of the node: room is the list that a node without fields takes, empty with
// capacity for the names, and a allocates the side record if the node needs one. A parse attaches
// the captures of a rule this way. It reports how many times the list grew by reallocating, the
// room of the lists it grew to and of the list of pairs that a node holding values only was
// converted to, as SetField does.
func (d *Data[N]) AttachFields(names []string, vals []*N, room Fields, a SideAlloc) (w FieldWrites) {
	fs, pairs := d.fieldsCap()
	w.Pairs = pairs
	if fs == nil {
		fs = room
	}
	for i, name := range names {
		if vals[i] == nil {
			continue
		}
		if grown := setFieldIn(&fs, name, vals[i]); grown > 0 {
			w.Grew++
			w.GrewPairs += grown
		}
	}
	d.SetFieldsIn(fs, a)
	return w
}

// setFieldIn is SetField on the list fs, which Counters counts and which reports the capacity of
// the new list if it grew by reallocating, 0 if it did not.
func setFieldIn(fs *Fields, name string, v any) (grown int) {
	for i := range *fs {
		if (*fs)[i].Name == name {
			(*fs)[i].Value = v
			return 0
		}
	}
	grew := len(*fs) == cap(*fs)
	*fs = append(*fs, NodeField{name, v})
	if grew {
		fieldGrowth.Add(1)
		grown = cap(*fs)
	}
	return grown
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
		// A node that holds values only and takes a payload converts to pairs here, which only
		// Counters counts: a parse gives no struct a payload of another form.
		fs, _ = d.fieldsCap()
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
	case formText:
		return f == formText
	case formElems:
		return f == formElems || f == formChunked || f == formNone
	case formChunked:
		return f == formElems || f == formChunked || f == formBox || f == formNone
	case formBox:
		return f == formBox || f == formChunked || f == formNone
	}
	return false
}

// Fresh reports the mark of a node that the rule or the operand line being evaluated made as its own value
// and has not finished: its end names or converts the node in place and clears the mark. The compiler
// decides which nodes get the mark (core.Attrs.Own). No other node has it, so no node that a result or a
// memo entry holds does, and nothing writes such a node.
func (d *Data[N]) Fresh() bool { return d.flags&FlagFresh != 0 }

// SetFresh sets the mark (Fresh). Its caller owns the node: a node without the mark may be read by another
// goroutine.
func (d *Data[N]) SetFresh(b bool) { d.flags = d.flags&^FlagFresh | FlagIf(b, FlagFresh) }

// Terminal reports that the node is a terminal.
func (d *Data[N]) Terminal() bool { return d.flags&FlagTerminal != 0 }

// SetTerminal sets whether the node is a terminal.
func (d *Data[N]) SetTerminal(b bool) { d.flags = d.flags&^FlagTerminal | FlagIf(b, FlagTerminal) }

// Labeled reports that the captures in the fields are output (source information was requested).
func (d *Data[N]) Labeled() bool { return d.flags&FlagLabeled != 0 }

// SetLabeled sets whether the captures in the fields are output.
func (d *Data[N]) SetLabeled(b bool) { d.flags = d.flags&^FlagLabeled | FlagIf(b, FlagLabeled) }
