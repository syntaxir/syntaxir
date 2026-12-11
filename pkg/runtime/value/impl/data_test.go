package valueimpl

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"testing"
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
	elems := NewElems(SeqKind, 0, 2, ab, 0)
	fields := NewData(KindOf("T", ""), 0, 0, 0).WithFields(Fields{{Name: "x", Value: 1}})
	chunked := NewData(ListKind, 0, 2, 0)
	chunked.SetChunked(NewChunked(ab))
	box := NewData(BoxKind, 0, 0, 0).WithBox(7)

	add("text", text, payloadReading{Text: "ab", Flat: true, FirstOK: true})
	add("elems", elems, payloadReading{Len: 2, Elems: ab, Flat: true, First: a, FirstOK: true})
	add("fields", fields, payloadReading{Flat: true, FirstOK: true, Fields: []string{"x"}})
	values := NewData(KindOf("T", "").WithLayout([]string{"x"}), 0, 0, 0).WithValues([]any{1})
	add("values", values, payloadReading{Flat: true, FirstOK: true, Fields: []string{"x"}})
	add("chunked", chunked, payloadReading{Len: 2, Elems: ab, Chunked: true})
	add("box", box, payloadReading{Box: 7, IsBox: true, Flat: true, FirstOK: true})
	add("text+fields", withFields(text), payloadReading{Text: "ab", Flat: true, Fields: []string{"x"}})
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
	fs, _ := d.fieldsCap()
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

// A struct held as values only reads as the same fields, in the same order, as one held as pairs
// after every sequence of writes, and stays values only exactly while the writes follow its layout.
func TestValuesOnlySetterRule(t *testing.T) {
	plain := KindOf("S", "")
	layout := plain.WithLayout([]string{"a", "b", "c"})
	if layout.Plain() != plain || layout == plain || plain.WithLayout([]string{"a", "b", "c"}) != layout || layout.TypeName() != "S" {
		t.Fatal("a layout kind is not interned beside its plain kind")
	}
	if plain.WithLayout([]string{"b", "a", "c"}) == layout {
		t.Fatal("two layouts share a kind")
	}
	// Names that hold the bytes a separator would use, or that a length prefix would, keep their
	// layouts apart.
	for _, pair := range [][2][]string{
		{{"a\x00b"}, {"a", "b"}},
		{{"1:a"}, {"a"}},
		{{"1:a1:b"}, {"a", "b"}},
		{{"", "a"}, {"0:", "a"}},
	} {
		if plain.WithLayout(pair[0]) == plain.WithLayout(pair[1]) {
			t.Errorf("the layouts %q and %q share a kind", pair[0], pair[1])
		}
	}
	capture := &Node{}
	type write struct {
		name string
		v    any
	}
	for _, c := range []struct {
		name   string
		writes []write
		attach bool
		values bool
	}{
		{"in layout order", []write{{"a", 1}, {"b", 2}, {"c", 3}}, false, true},
		{"a prefix", []write{{"a", 1}, {"b", 2}}, false, true},
		{"an overwrite", []write{{"a", 1}, {"b", 2}, {"a", 4}}, false, true},
		{"a nil value", []write{{"a", nil}, {"b", 2}}, false, true},
		{"out of order", []write{{"b", 2}, {"a", 1}}, false, false},
		{"a skipped name", []write{{"a", 1}, {"c", 3}}, false, false},
		{"a name outside the layout", []write{{"a", 1}, {"z", 9}}, false, false},
		{"captures merged", []write{{"a", 1}}, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := Counters().ValuesConverted
			v := NewData(layout, 0, 0, 0).WithValues(make([]any, 0, 3))
			p := NewData(plain, 0, 0, 0).WithFields(make(Fields, 0, 3))
			for _, w := range c.writes {
				v.SetField(w.name, w.v)
				p.SetField(w.name, w.v)
			}
			if c.attach {
				v.AttachFields([]string{"cap"}, []*Node{capture}, nil, nil)
				p.AttachFields([]string{"cap"}, []*Node{capture}, nil, nil)
			}
			if got, want := v.AppendFields(nil), p.AppendFields(nil); !reflect.DeepEqual(got, want) {
				t.Fatalf("fields %v, want %v", got, want)
			}
			if v.flags&flagValues != 0 != c.values || (v.Kind() == layout) != c.values || v.Kind().Plain() != plain {
				t.Fatalf("values only %t with kind layout %v, want %t", v.flags&flagValues != 0, v.Kind().Layout(), c.values)
			}
			if converted := Counters().ValuesConverted - before; converted != uint64(b2u(!c.values)) {
				t.Fatalf("%d conversions", converted)
			}
			for i := range v.NumFields() {
				f := v.FieldAt(i)
				if j := v.FieldIndex(f.Name); j != i {
					t.Fatalf("FieldIndex(%q) = %d, want %d", f.Name, j, i)
				}
				if got, ok := v.FieldValue(f.Name); !ok || got != f.Value {
					t.Fatalf("FieldValue(%q) = %v, %t", f.Name, got, ok)
				}
			}
			if got, want := v.SortedFields(), p.SortedFields(); !reflect.DeepEqual(got, want) {
				t.Fatalf("sorted %v, want %v", got, want)
			}
		})
	}
}

func b2u(b bool) int {
	if b {
		return 1
	}
	return 0
}

// A kind rewrite keeps the layout of a struct held as values only, and a reserved kind, which has
// none, converts it to pairs.
func TestValuesOnlyKindRewrite(t *testing.T) {
	layout := KindOf("S", "").WithLayout([]string{"a"})
	d := NewData(layout, 0, 0, 0).WithValues([]any{1})
	d.SetKind(KindOf("S", "rule"))
	if d.flags&flagValues == 0 || d.Kind().Plain() != KindOf("S", "rule") || !slices.Equal(d.Kind().Layout(), []string{"a"}) || d.FieldAt(0) != (NodeField{"a", 1}) {
		t.Fatalf("named kind: %+v", d.Kind())
	}
	d.SetKind(layout)
	if d.Kind() != layout {
		t.Fatal("back to the struct kind")
	}
	d.SetKind(SeqKind)
	if d.flags&flagValues != 0 || d.Kind() != SeqKind || d.FieldAt(0) != (NodeField{"a", 1}) {
		t.Fatal("a reserved kind kept values only")
	}
	e := NewData(KindOf("S", ""), 0, 0, 0).WithFields(Fields{{"a", 1}})
	e.SetKind(layout)
	if e.Kind() != KindOf("S", "") {
		t.Fatal("a node with pairs took a layout kind")
	}
	f := NewData(MatchKind, 0, 0, 0).WithFields(Fields{{"a", 1}})
	f.SetKind(nil)
	if f.Kind() != nil {
		t.Fatal("a nil kind")
	}
	v := NewData(layout, 0, 0, 0).WithValues([]any{1})
	v.SetKind(nil)
	if v.flags&flagValues != 0 || v.Kind() != nil || v.FieldAt(0) != (NodeField{"a", 1}) {
		t.Fatal("a nil kind kept values only")
	}
	f.SetPlainKind(NodeTypeKind("T", BaseTuple))
	if f.Kind() != NodeTypeKind("T", BaseTuple) {
		t.Fatal("SetPlainKind")
	}
	for name, set := range map[string]func(){
		"a values node": func() { w := NewData(layout, 0, 0, 0).WithValues([]any{1}); w.SetPlainKind(SeqKind) },
		"a layout kind": func() { f.SetPlainKind(layout) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("SetPlainKind of %s did not panic", name)
				}
			}()
			set()
		}()
	}
}
