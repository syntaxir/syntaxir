package libgo

import (
	"testing"

	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The cast table (conform.CastCases) on the compositions conforms, valueConforms, elemsConform and
// tupleConform of the node and the typed library (ActionConforms and the functions it calls, printed from
// Exec IR), through the check that Cast makes.

// castFieldType returns the type of a cast of the table as the library declares it.
func castFieldType(t *conform.CastType) *FieldType {
	f := &FieldType{Kind: t.Kind, Name: t.Name}
	if t.Elem != nil {
		f.Elem = castFieldType(t.Elem)
	}
	for _, a := range t.Alts {
		f.Alts = append(f.Alts, castFieldType(a))
	}
	return f
}

// nodeCastValue builds a value of the table in the node library.
func nodeCastValue(c *ActCtx, v conform.CastValue) any {
	text := func() *valueimpl.Node {
		return nodeOfData(new(valueimpl.NewString(MatchKind, 2, 4, "xyz", valueimpl.FlagTerminal)))
	}
	elems := func() []any {
		var out []any
		for _, e := range v.Elems {
			if e.Kind == "nilnode" {
				out = append(out, nil)
				continue
			}
			out = append(out, nodeCastValue(c, e))
		}
		return out
	}
	switch v.Kind {
	case "nil":
		return nil
	case "nilnode":
		return (*valueimpl.Node)(nil)
	case "int":
		return 1
	case "string":
		return "s"
	case "bool":
		return true
	case "text":
		return text()
	case "tuple":
		return nodeOfData(dataValue(valueimpl.NewData(SeqKind, 2, 5, 0).WithElems([]*valueimpl.Node{text(), text()})))
	case "rep":
		return nodeOfData(dataValue(valueimpl.NewData(ListKind, 2, 5, 0).WithElems([]*valueimpl.Node{text(), text()})))
	case "err":
		return nodeOfData(new(valueimpl.NewString(valueimpl.ErrorKind, 2, 4, "x", valueimpl.FlagTerminal)))
	case "struct":
		return c.fxStruct(v.Name)
	case "box":
		return nodeOfData(new(valueimpl.NewData(valueimpl.BoxKind, 0, 0, 0).WithBox(1)))
	case "list":
		return c.fxList(elems()...)
	case "tupleValue":
		return c.fxTuple(elems()...)
	}
	panic("no value " + v.Kind)
}

// typedCastValue builds a value of the table in the typed library.
func typedCastValue(v conform.CastValue) any {
	text := func() *TMatch {
		return &TMatch{Value: "xyz", start: 2, end: 4}
	}
	elems := func() []any {
		var out []any
		for _, e := range v.Elems {
			out = append(out, typedCastValue(e))
		}
		return out
	}
	switch v.Kind {
	case "nil", "nilnode":
		return nil
	case "int", "box":
		return 1
	case "string":
		return "s"
	case "bool":
		return true
	case "text":
		return text()
	case "tuple":
		return &TSeq{Typ: "tuple", Span: sxirinput.Span{Start: 2, End: 5}, Kids: []any{text(), text()}}
	case "rep":
		return &TSeq{Typ: "list", Span: sxirinput.Span{Start: 2, End: 5}, Kids: []any{text(), text()}}
	case "err":
		return NewTError(2, 4, "x", false)
	case "struct":
		return &memberStruct{name: v.Name}
	case "list":
		return &TSeq{Typ: TypeListValue, Kids: elems()}
	case "tupleValue":
		return &TSeq{Typ: TypeTupleValue, Kids: elems()}
	}
	panic("no value " + v.Kind)
}

func TestValueCastTable(t *testing.T) {
	for _, controlled := range []bool{false, true} {
		g := NewGrammar(100)
		for _, s := range conform.CastStructs {
			g.DeclareStruct(s)
		}
		p := &Parser{g: g}
		tp := &Parser{}
		if controlled {
			conformUnits(p, 0)
			conformUnits(tp, 0)
		}
		c := &ActCtx{P: p}
		// Under limit controls the library counts one unit for each element that the cast examines, the
		// steps of the table.
		if err := conform.RunCasts("node", controlled, func(typ *conform.CastType, v conform.CastValue) (bool, int) {
			val := nodeCastValue(c, v)
			before := p.Units
			ok := p.ActionConforms(castFieldType(typ), val)
			return ok, int(p.Units - before)
		}); err != nil {
			t.Errorf("controlled=%v: %v", controlled, err)
		}
		tparser := &TParser{Parser: tp}
		if err := conform.RunCasts("typed", controlled, func(typ *conform.CastType, v conform.CastValue) (bool, int) {
			val := typedCastValue(v)
			before := tp.Units
			ok := tparser.ActionConforms(castFieldType(typ), val)
			return ok, int(tp.Units - before)
		}); err != nil {
			t.Errorf("controlled=%v: %v", controlled, err)
		}
	}
}
