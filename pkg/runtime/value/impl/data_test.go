package valueimpl

import (
	"math"
	"reflect"
	"strconv"
	"testing"
	"unsafe"
)

// payloadReading is what the readers of the payload return for a node.
type payloadReading struct {
	Text           string
	Len            int
	Elems          []*Node
	Flat, FirstOK  bool
	First          *Node
	Fields         []string
	Box            any
	IsBox, Chunked bool
	Shift          bool
}

func readPayload(n *Node) payloadReading {
	d := &n.d
	r := payloadReading{Text: d.Text(), Len: d.Len(), Box: d.Box(), IsBox: d.IsBox(), Chunked: d.Chunked() != nil, Shift: n.IsShift()}
	for i := range d.Len() {
		x, _ := d.Elem(i)
		r.Elems = append(r.Elems, x)
	}
	_, r.Flat = d.Flat()
	r.First, r.FirstOK = d.First()
	for name := range d.AllFields() {
		r.Fields = append(r.Fields, name)
	}
	return r
}

// payloadNodes returns a node of every form of payload, alone and beside fields, with what its
// readers return.
func payloadNodes() (names []string, ns []*Node, want []payloadReading) {
	a, b := &Node{NewString(MatchKind, 0, 1, "a", 0)}, &Node{NewString(MatchKind, 1, 2, "b", 0)}
	ab := []*Node{a, b}
	add := func(name string, d Data[Node], w payloadReading) {
		names, ns, want = append(names, name), append(ns, &Node{d}), append(want, w)
	}
	withFields := func(d Data[Node]) Data[Node] {
		d.SetFields(Fields{{Name: "x", Value: 1}})
		return d
	}
	text := NewString(MatchKind, 0, 2, "ab", 0)
	long := NewData(MatchKind, 0, 4, 0)
	s := "long"
	long.setPayload(formLong, unsafe.Pointer(&s), 0, 0)
	elems := NewElems(SeqKind, 0, 2, ab, 0)
	fields := NewData(KindOf("T", ""), 0, 0, 0).WithFields(Fields{{Name: "x", Value: 1}})
	chunked := NewData(ListKind, 0, 2, 0)
	chunked.SetChunked(NewChunked(ab))
	box := NewData(BoxKind, 0, 0, 0).WithBox(7)

	add("text", text, payloadReading{Text: "ab", Flat: true, FirstOK: true})
	add("long", long, payloadReading{Text: "long", Flat: true, FirstOK: true})
	add("elems", elems, payloadReading{Len: 2, Elems: ab, Flat: true, First: a, FirstOK: true})
	add("fields", fields, payloadReading{Flat: true, FirstOK: true, Fields: []string{"x"}})
	add("chunked", chunked, payloadReading{Len: 2, Elems: ab, Chunked: true})
	add("box", box, payloadReading{Box: 7, IsBox: true, Flat: true, FirstOK: true})
	add("text+fields", withFields(text), payloadReading{Text: "ab", Flat: true, Fields: []string{"x"}})
	add("long+fields", withFields(long), payloadReading{Text: "long", Flat: true, Fields: []string{"x"}})
	add("elems+fields", withFields(elems), payloadReading{Len: 2, Elems: ab, Flat: true, Fields: []string{"x"}})
	add("chunked+fields", withFields(chunked), payloadReading{Len: 2, Elems: ab, Chunked: true, Fields: []string{"x"}})
	add("box+fields", withFields(box), payloadReading{Box: 7, IsBox: true, Flat: true, Fields: []string{"x"}})
	shift := ShiftHeap(&Node{text}, 1)
	names, ns, want = append(names, "shift"), append(ns, shift), append(want, payloadReading{Flat: true, Shift: true})
	return names, ns, want
}

// Every reader of the payload decides by its form alone: each form reads the same under every
// kind that the node's kind is rewritten to after the payload is set, as a rule's named kind, an
// Operators Rule's kind and the library's conversion to a named node type rewrite it.
func TestPayloadReadByFormOnly(t *testing.T) {
	kinds := []*Kind{nil, MatchKind, SeqKind, ListKind, ErrorKind, MissingKind, BoxKind, TupleValueKind, ListValueKind, ShiftKind,
		KindOf("T", ""), NodeTypeKind("S", BaseString), NodeTypeKind("L", BaseList), KindOf(TypeString, "r")}
	names, ns, want := payloadNodes()
	for i, n := range ns {
		if got := readPayload(n); !reflect.DeepEqual(got, want[i]) {
			t.Errorf("%s: read %+v, want %+v", names[i], got, want[i])
		}
		for _, k := range kinds {
			n.d.SetKind(k)
			for _, terminal := range []bool{false, true} {
				n.d.SetTerminal(terminal)
				if got := readPayload(n); !reflect.DeepEqual(got, want[i]) {
					t.Errorf("%s under kind %v (terminal %v): read %+v, want %+v", names[i], k, terminal, got, want[i])
				}
			}
		}
	}
}

// The spare capacity of a field array saturates at math.MaxUint16: a list that has used it up
// grows by reallocating, which Counters counts, even if its array has room left, and keeps every
// field.
func TestFieldSpareSaturates(t *testing.T) {
	const room = math.MaxUint16 + 100
	d := NewData(KindOf("T", ""), 0, 0, 0).WithFields(append(make(Fields, 0, 1+room), NodeField{"f0", 0}))
	if d.spare != math.MaxUint16 {
		t.Fatalf("spare = %d, want %d", d.spare, math.MaxUint16)
	}
	fs := d.fieldsCap()
	if cap(fs) != 1+math.MaxUint16 {
		t.Fatalf("the node keeps a capacity of %d, want %d", cap(fs), 1+math.MaxUint16)
	}
	before := Counters().FieldGrowth
	for i := 1; i < cap(fs); i++ {
		fs = append(fs, NodeField{"f" + strconv.Itoa(i), i})
	}
	d.SetFields(fs)
	if got := Counters().FieldGrowth; got != before {
		t.Fatalf("filling the spare capacity grew the list %d times", got-before)
	}
	d.SetField("last", -1)
	if got := Counters().FieldGrowth - before; got != 1 {
		t.Fatalf("SetField past the spare capacity grew the list %d times, want 1", got)
	}
	got := d.fields()
	if len(got) != 2+math.MaxUint16 {
		t.Fatalf("%d fields, want %d", len(got), 2+math.MaxUint16)
	}
	for i, f := range got[:len(got)-1] {
		if f.Name != "f"+strconv.Itoa(i) || f.Value != i {
			t.Fatalf("field %d = %v", i, f)
		}
	}
	if f := got[len(got)-1]; f.Name != "last" || f.Value != -1 {
		t.Fatalf("last field = %v", f)
	}
}
