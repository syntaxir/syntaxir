package libgo

import (
	"testing"

	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The member table (conform.MemberCases) on the composition member of the node and the typed library
// (ActionMember, printed from Exec IR), through Member, which a generated parser calls.

// memberCanon returns the canonical form of a value of the node library (conform.MemberCanon).
func memberCanon(x any) string {
	switch x := x.(type) {
	case nil:
		return conform.MemberCanon("nil", nil, nil)
	case int:
		return conform.MemberCanon("int", x, nil)
	case string:
		return conform.MemberCanon("string", x, nil)
	case bool:
		return conform.MemberCanon("bool", x, nil)
	case *valueimpl.Node:
		if x == nil {
			return conform.MemberCanon("nil", nil, nil)
		}
		elems := func() []string {
			var out []string
			for _, k := range D(x).All() {
				out = append(out, memberCanon(UnboxNode(valueimpl.ShiftHeap(k.Node, k.Dist))))
			}
			return out
		}
		switch D(x).Kind() {
		case valueimpl.BoxKind:
			return "box " + memberCanon(D(x).Box())
		case valueimpl.ListValueKind:
			return conform.MemberCanon("list", nil, elems())
		case valueimpl.TupleValueKind:
			return conform.MemberCanon("tuple", nil, elems())
		}
		return x.Type()
	}
	panic("not a value of the node library")
}

// memberRead returns the canonical result of read, or the text of the failure it raises.
func memberRead(read func() any, canon func(any) string) (out string) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(evalError)
			if !ok {
				panic(r)
			}
			out = "error: " + e.msg
		}
	}()
	return canon(read())
}

// nodeMemberFixture returns the context of a node parser, with a budget control if controlled, and the
// values of the fixture.
func nodeMemberFixture(controlled bool) (*ActCtx, map[string]any) {
	g := NewGrammar(100)
	for _, s := range conform.MemberStructs {
		var pairs []string
		for _, f := range s.Fields {
			pairs = append(pairs, f[0], f[1])
		}
		g.DeclareStruct(s.Name, pairs...)
	}
	p := &Parser{g: g}
	if controlled {
		conformUnits(p, 0)
	}
	c := &ActCtx{P: p}
	node := nodeOfData(new(valueimpl.NewData(SeqKind, 2, 5, 0)))
	D(node).SetField("y", nodeOfData(new(valueimpl.NewData(valueimpl.BoxKind, 0, 0, 0).WithBox(7))))
	return c, map[string]any{
		conform.MemberNil:   nil,
		conform.MemberInt:   1,
		conform.MemberNode:  node,
		conform.MemberEmpty: c.fxStruct("S"),
		conform.MemberSet:   c.fxStruct("S", "A", 3, "B", "x"),
		conform.MemberList:  c.fxList(),
	}
}

// memberStruct is a struct of the typed library, as a generated struct type is: it holds every field of
// its type, each set or at its zero value.
type memberStruct struct {
	sxirinput.Span
	name   string
	fields map[string]any
}

func (v *memberStruct) TSpan() (int, int)              { return v.Range() }
func (v *memberStruct) TSetSpan(start, end int)        { v.Start, v.End = int32(start), int32(end) }
func (v *memberStruct) TName() string                  { return v.name }
func (v *memberStruct) TText() (string, bool)          { return "", false }
func (v *memberStruct) TKids() []any                   { return nil }
func (v *memberStruct) TStruct() bool                  { return true }
func (v *memberStruct) TFresh() bool                   { return false }
func (v *memberStruct) TSetFresh(bool)                 {}
func (v *memberStruct) TField(name string) (any, bool) { f, ok := v.fields[name]; return f, ok }

// tmemberCanon returns the canonical form of a value of the typed library.
func tmemberCanon(x any) string {
	switch x := x.(type) {
	case nil:
		return conform.MemberCanon("nil", nil, nil)
	case int:
		return conform.MemberCanon("int", x, nil)
	case string:
		return conform.MemberCanon("string", x, nil)
	case bool:
		return conform.MemberCanon("bool", x, nil)
	case *TSeq:
		var elems []string
		for _, k := range x.Kids {
			elems = append(elems, tmemberCanon(k))
		}
		switch x.Typ {
		case TypeListValue:
			return conform.MemberCanon("list", nil, elems)
		case TypeTupleValue:
			return conform.MemberCanon("tuple", nil, elems)
		}
		return x.TName()
	case TVal:
		return x.TName()
	}
	panic("not a value of the typed library")
}

// typedMemberFixture returns the context of a typed parser and the values of the fixture.
func typedMemberFixture(controlled bool) (*TActCtx, map[string]any) {
	p := &Parser{}
	if controlled {
		conformUnits(p, 0)
	}
	c := &TActCtx{P: &TParser{Parser: p}}
	s := func(a int, b string) *memberStruct {
		return &memberStruct{name: "S", fields: map[string]any{"A": a, "B": b, "L": &TSeq{Typ: TypeListValue},
			"T": &TSeq{Typ: TypeTupleValue, Kids: []any{0, ""}}, "In": &memberStruct{name: "Inner", fields: map[string]any{"N": 0}}}}
	}
	node := &TSeq{Typ: "tuple", Span: sxirinput.Span{Start: 2, End: 5}}
	node.set("y", 7)
	return c, map[string]any{
		conform.MemberNil:   nil,
		conform.MemberInt:   1,
		conform.MemberNode:  node,
		conform.MemberEmpty: s(0, ""),
		conform.MemberSet:   s(3, "x"),
		conform.MemberList:  &TSeq{Typ: TypeListValue},
	}
}

func TestValueMemberTable(t *testing.T) {
	for _, controlled := range []bool{false, true} {
		c, vals := nodeMemberFixture(controlled)
		if err := conform.RunMembers("node", func(value, member string) string {
			return memberRead(func() any { return c.fxMember(vals[value], member) }, memberCanon)
		}); err != nil {
			t.Errorf("controlled=%v: %v", controlled, err)
		}
		tc, tvals := typedMemberFixture(controlled)
		if err := conform.RunMembers("typed", func(value, member string) string {
			return memberRead(func() any { return tc.fxMember(tvals[value], member) }, tmemberCanon)
		}); err != nil {
			t.Errorf("controlled=%v: %v", controlled, err)
		}
	}
}
