package print

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/tval"
)

// Values in registers of their static types (design record 102): the operations of the dialect tval as Go code.
// A static value type is the Go type of its type of the grammar (goType): a pointer to the struct, or the
// interface of the join.

// staticType returns the Go type of the static value type name of the module m.
func (g *Generator) staticType(m *code.Module, name string) string {
	s := m.Static(name)
	if s == nil {
		panic("internal error: no static value type " + name)
	}
	return g.typedGen.goType(s.Source.(types.Ty))
}

// staticUp returns the value x, the argument of the call c of tval.up in the module m, as a value of the join
// that c names.
func (g *Generator) staticUp(m *code.Module, c *code.Call, x string) string {
	// The interfaces of two joins need not have each other's methods, so the conversion goes through the value.
	return "any(" + x + ").(" + g.staticType(m, string(c.Imm.(tval.Type))) + ")"
}

// staticCtor is a constructor of a struct type that returns its static type: static and elems are the masks of
// the fields that it takes in their own types and as the elements of a list, and ctx says that it takes the
// context of the action rather than the parser and the range.
type staticCtor struct {
	typ           string
	static, elems uint64
	ctx           bool
}

func (c staticCtor) name() string {
	s := "tnew"
	if c.ctx {
		s = "tnewc"
	}
	s += "_" + c.typ
	if c.static != 0 {
		s += fmt.Sprintf("_s%x", c.static)
	}
	if c.elems != 0 {
		s += fmt.Sprintf("_e%x", c.elems)
	}
	return s
}

// staticNew returns the call of the constructor that the call c of tval.new with the arguments a stands for, in a
// rule entered at the offset start, or in an action that reads its context if start is empty.
func (t *TypedGen) staticNew(c *code.Call, a []string, start string) string {
	n := c.Imm.(tval.New)
	k := staticCtor{typ: n.Type, ctx: start == ""}
	var args []string
	switch {
	case k.ctx:
		args = append(args, "c")
	case t.spanless():
		args = append(args, "p")
	default:
		args = append(args, "p", "p.At("+start+")", "p.At(p.Pos)")
	}
	for i, f := range t.Info.Fields[n.Type] {
		x := a[i]
		switch arg, _ := c.Args[i].(*code.Call); {
		case i < 64 && n.Elems&(1<<i) != 0:
			if t.elemsField(f.Name, f.T) {
				k.elems |= 1 << i
			} else {
				x = "any(c.P.ActionHull(c, false, " + x + "))"
			}
		case i < 64 && arg != nil && arg.Callee == tval.OpCapture:
			k.static |= 1 << i
		}
		args = append(args, x)
	}
	if t.elemsDeclared && !t.staticCtors[k] {
		t.staticCtorDecl(&t.lateCtors, k)
	}
	t.staticCtors[k] = true
	return k.name() + "(" + strings.Join(args, ", ") + ")"
}

// staticCtorsDecls writes the constructors that staticNew calls for the tables printed so far; a table printed later
// declares the others that it calls in lateCtors (elemCtorsDecls).
func (t *TypedGen) staticCtorsDecls(b *strings.Builder) {
	for _, k := range slices.SortedFunc(maps.Keys(t.staticCtors), func(x, y staticCtor) int { return cmp.Compare(x.name(), y.name()) }) {
		t.staticCtorDecl(b, k)
	}
}

// staticCtorDecl writes the constructor k: it makes the struct as tmk_T does for the result of a rule, with the same
// conversion steps (elemCtorDecl), from the fields that it takes in their own types as they are.
func (t *TypedGen) staticCtorDecl(b *strings.Builder, k staticCtor) {
	fields := t.Info.Fields[k.typ]
	params, parser := []string{"p *TParser"}, "p"
	if k.ctx {
		params, parser = []string{"c *TActCtx"}, "c.P"
	} else if !t.spanless() {
		params = append(params, "start, end int32")
	}
	for i, f := range fields {
		typ := "any"
		switch bit := uint64(1) << i; {
		case k.elems&bit != 0:
			typ = "[]any"
		case k.static&bit != 0:
			typ = t.goType(f.T)
		}
		params = append(params, fmt.Sprintf("f%d %s", i, typ))
	}
	ref := "*" + t.ref(k.typ)
	fmt.Fprintf(b, "// %[1]s makes the %[2]s that is the result of a rule.\nfunc %[1]s(%[3]s) %[4]s {\n\ta := %[5]s.Ext.(*tslabs)\n\tv := astNew(&a.t%[2]s)\n", k.name(), k.typ, strings.Join(params, ", "), ref, parser)
	for i, f := range fields {
		x := fmt.Sprintf("f%d", i)
		switch bit := uint64(1) << i; {
		case k.elems&bit != 0:
			b.WriteString("\ta.spend()\n")
			x = t.elemsConv(f.T.(types.ListTy), x, "a")
		case k.static&bit == 0:
			x = t.dconv(f.T, x, "a")
		}
		fmt.Fprintf(b, "\tv.%s = %s\n", t.fieldGo(f.Name), x)
	}
	b.WriteString(t.rangeStatements(k.typ))
	switch {
	case t.spanless():
	case k.ctx:
		b.WriteString("\ts, e := c.Range()\n\tv.Span = Span{Start: int32(s), End: int32(e)}\n")
	default:
		b.WriteString("\tv.Span = Span{Start: start, End: end}\n")
	}
	b.WriteString("\treturn v\n}\n\n")
}
