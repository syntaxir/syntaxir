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

// pickRange returns the Go type in which a rule or an action returns a value of the static value type name of
// the module m: the type itself, or a range of the scratch stack for a list type.
func (g *Generator) pickRange(m *code.Module, name string) string {
	if m.Static(name).IsList() {
		return stackRange
	}
	return g.staticType(m, name)
}

// stackRange is the Go type of a range of a scratch stack.
const stackRange = "StackRange"

// listType returns the list type that the static value type name of the table being printed is.
func (g *Generator) listType(name string) types.ListTy {
	return g.Exec.IR.Actions.Module().Static(name).Source.(types.ListTy)
}

// listName returns the name of the converter of the list type name, by which its chunk and its scratch stack are
// named.
func (g *Generator) listName(name string) string {
	conv := g.typedGen.dconv(g.listType(name), "nil", "a")
	return conv[:strings.IndexByte(conv, '(')]
}

// stackOf returns the field of tslabs that is the scratch stack of the list type name.
func (g *Generator) stackOf(name string) string {
	t, l := g.typedGen, g.listName(name)
	if t.listsDeclared && !t.stacks[l] {
		panic("internal error: a typed table printed after the typed values gathers on the scratch stack of " + l + ", which they do not declare")
	}
	t.stacks[l] = true
	return l + "Stack"
}

// isStatic reports whether the expression e of the function printed has a static type rather than that of the values
// of the runtime.
func (p *primPrinter) isStatic(e code.Expr) bool {
	return p.exprType(e).Kind == code.KStatic
}

// exprType returns the type of the expression e of the function printed where it is a local or a value of
// the typed result storage, and the zero type otherwise.
func (p *primPrinter) exprType(e code.Expr) code.Type {
	switch e := e.(type) {
	case *code.Local:
		return p.typeOf(e.Name)
	case *code.Call:
		m := p.g.table.Module.Module()
		switch e.Callee {
		case tval.OpUp:
			if p.exprType(e.Args[0]).Kind == code.KStr {
				return code.TStr(string(e.Imm.(tval.Type)))
			}
			return code.TStatic(string(e.Imm.(tval.Type)))
		case tval.OpUnbox:
			name := string(e.Imm.(tval.Type))
			if s := m.Static(name); s != nil && !s.String && m.Offsets(name) {
				return code.TStr(name)
			}
			return code.TStatic(name)
		case tval.OpHold:
			return code.TStr(p.exprType(e.Args[0]).Handle)
		case tval.OpStr:
			return code.TStatic(p.exprType(e.Args[0]).Handle)
		case tval.OpOffsets:
			return code.TStr(string(e.Imm.(tval.Type)))
		case tval.OpEval:
			if name := e.Imm.(tval.Eval).Type; !m.Static(name).IsList() {
				return code.TStatic(name)
			}
		}
	}
	return code.Type{}
}

// handleOf returns the list type of the local e of the function printed, a height or a range of its stack.
func (p *primPrinter) handleOf(e code.Expr) string {
	if c, ok := e.(*code.Call); ok && c.Callee == tval.OpEnd {
		e = c.Args[0]
	}
	return p.typeOf(e.(*code.Local).Name).Handle
}

// typeOf returns the type of the local name of the function printed.
func (p *primPrinter) typeOf(name string) code.Type {
	for _, v := range p.fn.Locals {
		if v.Name == name {
			return v.Type
		}
	}
	panic("internal error: no local " + name)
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
		case i < 64 && arg != nil && (arg.Callee == tval.OpCapture || arg.Callee == tval.OpTake):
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

// stacksDecl writes the scratch stacks of the lists that the tables printed so far gather (stackOf), and the methods
// by which the pooled parser keeps them (StackSet in the library).
func (t *TypedGen) stacksDecl(b *strings.Builder) {
	if len(t.stacks) == 0 {
		return
	}
	b.WriteString("// tstacks holds the scratch stacks on which the rules gather the elements of lists.\ntype tstacks struct {\n")
	var keep strings.Builder
	for _, l := range t.tlistOrder {
		if t.stacks[l.name] {
			fmt.Fprintf(b, "\t%sStack Stack[%s]\n", l.name, t.goType(l.elem))
			fmt.Fprintf(&keep, "\ta.%sStack.Keep(b)\n", l.name)
		}
	}
	b.WriteString("}\n\nvar _ StackSet = (*tslabs)(nil)\n\n// LendStacks gives the parse the scratch stacks that the parser kept.\nfunc (a *tslabs) LendStacks(kept any) {\n\tif k, ok := kept.(*tstacks); ok {\n\t\ta.kept, a.tstacks = k, *k\n\t}\n}\n\n")
	b.WriteString("// KeepStacks returns the scratch stacks for later parses, within the budget.\nfunc (a *tslabs) KeepStacks(b *StackBudget) any {\n" + keep.String() + "\tk := a.kept\n\tif k == nil {\n\t\tk = new(tstacks)\n\t}\n\t*k = a.tstacks\n\ta.kept, a.tstacks = nil, tstacks{}\n\treturn k\n}\n\n")
}

// strType is the Go type of a register that holds a value of a string node type as the offsets of its match.
const strType = "tstr"

// strNode returns the name of the function that makes the node of the string node type name from the offsets
// of its match (tval.str), recording that the tables printed hold its values as offsets.
func (t *TypedGen) strNode(name string) string {
	if t.listsDeclared && !t.strs[name] {
		panic("internal error: a typed table printed after the typed values makes nodes of " + name + ", whose storage they do not declare")
	}
	t.strs[name] = true
	return "tstr_" + name
}

// strBox returns the value of the runtime of the offsets o of a value of the string node type name (tbox_name).
func (t *TypedGen) strBox(name, o string) string {
	t.strNode(name)
	return fmt.Sprintf("tbox_%s(p, %s)", name, o)
}

// joinType is the generic Go type of a register that holds a value of a join that holds string node types
// (code.Module.Offsets).
const joinType = "tjoin"

// joinReg returns the Go type of a register that holds a value of the join name of m, of the Go type goType, in
// the offsets form, recording that the tables printed hold its string node types as offsets.
func (t *TypedGen) joinReg(m *code.Module, name, goType string) string {
	for _, n := range m.Static(name).Members {
		if s := m.Static(n); s != nil && s.String {
			t.strNode(n)
		}
	}
	t.joins = true
	return joinType + "[" + goType + "]"
}

// strNames returns the string node types of strs, sorted.
func (t *TypedGen) strNames() []string { return slices.Sorted(maps.Keys(t.strs)) }

// strDecls writes the type of the offsets and, for each string node type of strs, the function that makes its
// node from offsets and the one that makes the match cell of the runtime that holds them.
//
// The runtime holds one match cell per memoized match, which it publishes once, so every value that holds the
// cell shares its node. A node is made at the place that stores the value (tval.str), which a parse may
// evaluate more than once for one memoized match, so the memo entry holds a match cell as the runtime's entry
// does, and the offsets that it hands out are that cell: a place that stores them publishes the cell, and the
// cell of the runtime that holds them (tbox_name) is that cell, which publication makes the node of when the
// result takes it. Offsets that no memo entry handed out have no cell, as the match cell of a call that the
// runtime does not memoize is its own: a place makes the node of them, and the runtime a cell.
func (t *TypedGen) strDecls(b *strings.Builder) {
	if len(t.strs) == 0 {
		return
	}
	fmt.Fprintf(b, "// %[1]s holds a value of a string node type as the offsets of its match, or as the match cell that the\n// memo entry of a rule handed out, which stands for the offsets.\ntype %[1]s struct {\n\tstart, end int\n\tc          *%[2]s.TMatch\n}\n\n", strType, libAlias)
	for _, name := range t.strNames() {
		id := t.G.nodeTypeID(name)
		// The node comes from the storage of the published string nodes, as publication's copy of a match
		// cell does (TMatchAs).
		fmt.Fprintf(b, "// tstr_%[1]s returns the %[1]s node of the input between the offsets of o: the published node of their\n// memo entry's cell, or a new node if they have none.\nfunc tstr_%[1]s(p *TParser, o %[2]s) *%[3]s {\n\tif o.c != nil {\n\t\treturn TMatchAs[%[3]s](p.Ext, o.c)\n\t}\n\tv := p.Ext.(*tslabs).TAllocMatch()\n\tv.Value = p.Text(o.start, o.end)\n\tv.Span = Span{Start: p.At(o.start), End: p.At(o.end)}\n\treturn TNodeAs[%[3]s](v)\n}\n\n", name, strType, t.ref(name))
		fmt.Fprintf(b, "// tbox_%[1]s returns the match cell of the runtime of the %[1]s value of the offsets o: the cell of their memo\n// entry, or a new cell if they have none.\nfunc tbox_%[1]s(p *TParser, o %[2]s) any {\n\tif o.c != nil {\n\t\treturn o.c\n\t}\n\tm := p.%[4]s(o.start, o.end, p.Text(o.start, o.end), false)\n\tm.Nt = %[3]s\n\treturn m\n}\n\n", name, strType, id, t.G.offsetsCellMethod())
	}
	if !t.joins {
		return
	}
	// A join holds the offsets of a string node, as a register of the string node type does, until a store
	// takes its value; tnodeOf and tboxOf make the node and the match cell of the offsets of each string node
	// type that a join holds, by its node type.
	var nodes, boxes strings.Builder
	for _, name := range t.strNames() {
		id := t.G.nodeTypeID(name)
		fmt.Fprintf(&nodes, "\tcase %s:\n\t\treturn tstr_%s(p, o)\n", id, name)
		fmt.Fprintf(&boxes, "\tcase %s:\n\t\treturn tbox_%s(p, o)\n", id, name)
	}
	fmt.Fprintf(b, "// %[1]s holds a value of the join J, which holds string node types: a string node as the offsets of its match\n// with its node type nt, of which no node is made yet, or with nt 0 the value v of another member.\ntype %[1]s[J any] struct {\n\to  %[2]s\n\tnt uint16\n\tv  J\n}\n\n", joinType, strType)
	fmt.Fprintf(b, "// tnodeOf returns the node of the string node type nt of the offsets o.\nfunc tnodeOf(p *TParser, o %[1]s, nt uint16) any {\n\tswitch nt {\n%[2]s\t}\n\tpanic(\"internal error: offsets of no string node type\")\n}\n\n", strType, nodes.String())
	fmt.Fprintf(b, "// tboxOf returns the match cell of the runtime of the string node type nt of the offsets o.\nfunc tboxOf(p *TParser, o %[1]s, nt uint16) any {\n\tswitch nt {\n%[2]s\t}\n\tpanic(\"internal error: offsets of no string node type\")\n}\n\n", strType, boxes.String())
	fmt.Fprintf(b, "// %[1]sUp returns x as a value of the join J, which holds the join K.\nfunc %[1]sUp[J, K any](x %[1]s[K]) %[1]s[J] {\n\tv, _ := any(x.v).(J)\n\treturn %[1]s[J]{x.o, x.nt, v}\n}\n\n", joinType)
	fmt.Fprintf(b, "// %[1]sNode returns the value of x that a store keeps: the node of its offsets, or its value.\nfunc %[1]sNode[J any](p *TParser, x %[1]s[J]) J {\n\tif x.nt == 0 {\n\t\treturn x.v\n\t}\n\treturn tnodeOf(p, x.o, x.nt).(J)\n}\n\n", joinType)
	fmt.Fprintf(b, "// %[1]sBox returns the value of the runtime of x: the match cell of its offsets, or its value.\nfunc %[1]sBox[J any](p *TParser, x %[1]s[J]) any {\n\tif x.nt == 0 {\n\t\treturn x.v\n\t}\n\treturn tboxOf(p, x.o, x.nt)\n}\n\n", joinType)
	if t.joinMemo {
		fmt.Fprintf(b, "// %[1]sHit returns the value of a memo entry of a rule of the join J: the offsets that its match cell stands\n// for, or its value.\nfunc %[1]sHit[J any](v any) %[1]s[J] {\n\tif c, ok := v.(*%[2]s.TMatch); ok {\n\t\treturn %[1]s[J]{o: %[3]s{c: c}, nt: c.Nt}\n\t}\n\treturn %[1]s[J]{v: v.(J)}\n}\n\n", joinType, libAlias, strType)
		fmt.Fprintf(b, "// %[1]sMemo returns what the memo entry of a rule of the join J keeps of x: the match cell of its offsets, which\n// it makes if no memo entry handed them out, or its value.\nfunc %[1]sMemo[J any](p *TParser, x *%[1]s[J]) any {\n\tif x.nt == 0 {\n\t\treturn x.v\n\t}\n\tif x.o.c == nil {\n\t\tx.o.c = p.%[2]s(x.o.start, x.o.end, p.Text(x.o.start, x.o.end), false)\n\t\tx.o.c.Nt = x.nt\n\t}\n\treturn x.o.c\n}\n\n", joinType, t.G.offsetsCellMethod())
	}
}
