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
	"syntaxir.dev/sxir/internal/ir/core"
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
			return code.TStr(e.Imm.(tval.Offsets).Type)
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

// name returns the name of the constructor. The masks stand before the type, whose name starts with an uppercase
// letter, so no type takes the name of another's constructor.
func (c staticCtor) name() string {
	s := "tnew"
	if c.ctx {
		s = "tnewc"
	}
	s += "_"
	if c.static != 0 {
		s += fmt.Sprintf("s%x_", c.static)
	}
	if c.elems != 0 {
		s += fmt.Sprintf("e%x_", c.elems)
	}
	return s + c.typ
}

// staticNew returns the call of the constructor that the call c of tval.new with the arguments a stands for, in a
// rule entered at the offset start, or in an action that reads its context if start is empty. The struct has the
// range from start to the position, or between the positions at if they are set.
func (t *TypedGen) staticNew(c *code.Call, a []string, start string, at [2]string) string {
	n := c.Imm.(tval.New)
	k := staticCtor{typ: n.Type, ctx: start == ""}
	var args []string
	switch {
	case k.ctx:
		args = append(args, "c")
	case t.spanless():
		args = append(args, "p")
	case at[0] != "":
		args = append(args, "p", at[0], at[1])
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
	return strHelper("tstr", name)
}

// strOffsets returns the value of the string node type of x that the input between the offsets start and end makes, as
// a register holds it (tval.offsets): toff_name, or tlit_name for the match of a literal.
func (t *TypedGen) strOffsets(x tval.Offsets, start, end string) string {
	t.strNode(x.Type)
	if !x.Literal {
		return fmt.Sprintf("%s(p, %s, %s)", strHelper("toff", x.Type), start, end)
	}
	if t.listsDeclared && !t.strLits[x.Type] {
		panic("internal error: a typed table printed after the typed values holds offsets of literals of " + x.Type + ", for which they declare no function")
	}
	t.strLits[x.Type] = true
	return fmt.Sprintf("%s(p, %s, %s, %q)", strHelper("tlit", x.Type), start, end, x.Text)
}

// strReturn returns the statements that make v, the result of a function that returns it next, of the input between
// the offsets start and end, as strOffsets does. On reader input they return the match cell at once: where the cell and
// the offsets meet in one variable, the compiler moves the three words of the register between machine registers on
// string input too, which costs more than the test.
func (t *TypedGen) strReturn(name, v, start, end string) string {
	t.strNode(name)
	return fmt.Sprintf("if p.Stream != nil {\nreturn %s(%s, %s, p), true\n}\n%s = %s{start: %[2]s, end: %[3]s}", strHelper("tread", name), start, end, v, strType)
}

// strBox returns the value of the runtime of the offsets o of a value of the string node type name (tbox_name).
func (t *TypedGen) strBox(name, o string) string {
	t.strNode(name)
	return fmt.Sprintf("%s(p, %s)", strHelper("tbox", name), o)
}

// strHelper returns the name of the helper kind of the string node type name: kind_name for a named type, and
// kind0, which no name gives, for the plain node[string] (core.PlainString).
func strHelper(kind, name string) string {
	if name == core.PlainString {
		return kind + "0"
	}
	return kind + "_" + name
}

// strRef returns the Go type of a node of the string node type name, without the pointer.
func (t *TypedGen) strRef(name string) string {
	if name == core.PlainString {
		return t.ref("TNode[string]")
	}
	return t.ref(name)
}

// cellType returns the statement that gives the match cell m the node type of the string node type name, or ""
// for the plain node[string], whose cell has none, as the cell of a capture.
func (t *TypedGen) cellType(m, name string) string {
	if name == core.PlainString {
		return ""
	}
	return m + ".Nt = " + t.G.nodeTypeID(name)
}

// heldJoin is a held join (code.StaticType.Held) whose values the tables printed hold in the offsets form.
type heldJoin struct {
	// goType is the Go type of the join, and strs are the string node types that it holds, sorted.
	goType string
	strs   []string
	// memo reports that a memoized rule returns a value of the join (splitDoor).
	memo bool
}

// joinReg returns the name of the Go type of a register that holds a value of the held join name of m, of the Go
// type goType, in the offsets form, recording that the tables printed hold it and its string node types as offsets.
func (t *TypedGen) joinReg(m *code.Module, name, goType string) string {
	reg := "tjoin_" + goType[strings.LastIndex(goType, ".")+1:]
	if t.joins[reg] == nil {
		j := &heldJoin{goType: goType}
		for _, n := range m.Static(name).Members {
			if s := m.Static(n); s != nil && s.String {
				t.strNode(n)
				j.strs = append(j.strs, n)
			}
		}
		slices.Sort(j.strs)
		t.joins[reg] = j
	}
	return reg
}

// joinHelper returns the name of the helper kind of the register type reg of a held join (joinReg).
func joinHelper(kind, reg string) string { return strings.Replace(reg, "tjoin_", "tjoin"+kind+"_", 1) }

// joinUp returns the name of the function that converts a value of the held join of the register type from to the
// held join of the register type to, which holds it, recording the pair.
func (t *TypedGen) joinUp(to, from string) string {
	t.joinUps[[2]string{to, from}] = true
	return joinUpName(to, from)
}

// joinUpName returns the name of the function that joinUp records. It gives the length of to, so that no two pairs
// have one name.
func joinUpName(to, from string) string {
	return joinHelper(fmt.Sprintf("Up%d", len(to)), to) + strings.TrimPrefix(from, "tjoin")
}

// joinHold returns the value of the register type reg of a held join that holds the offsets o of the string node
// type name: a nil pointer of the node's type marks them.
func (t *TypedGen) joinHold(reg, name, o string) string {
	return fmt.Sprintf("%s{start: int32(%s.start), end: int32(%[2]s.end), c: %[2]s.c, v: (*%s)(nil)}", reg, o, t.ref(name))
}

// strNames returns the string node types of strs, sorted.
func (t *TypedGen) strNames() []string { return slices.Sorted(maps.Keys(t.strs)) }

// strDecls writes the type of the offsets and, for each string node type of strs, the functions that make a
// register of it (strOffsets), the function that makes its node from offsets and the one that makes the match
// cell of the runtime that holds them.
//
// Offsets stand for a text only where a text is a slice of the input. The text of a reader's input is a copy that
// Memory counts, and the copies of short texts share a snapshot only while the texts are taken in the order of the
// input (streamText in the library). A store takes them later, after the rest of its rule, so on reader input the
// register takes the match cell at the match, as the parser without static types does, with the constant of a
// literal: the same copies in the same order. The cell is made in a function that never inlines, so that the
// functions that test for reader input do. The functions of the cell take the offsets first, in the registers in which
// a tstr returns its offsets, so string input pays the test and no moves for the call that it does not make.
//
// The runtime holds one match cell per memoized match, which it publishes once, so every value that holds the
// cell shares its node. A node is made at the place that stores the value (tval.str), which a parse may
// evaluate more than once for one memoized match, so the memo entry holds a match cell as the runtime's entry
// does, and the offsets that it hands out are that cell: a place that stores them publishes the cell, and the
// cell of the runtime that holds them (tbox_name) is that cell, which publication makes the node of when the
// result takes it. Offsets of string input that no memo entry handed out have no cell, as the match cell of a call
// that the runtime does not memoize is its own: a place makes the node of them, and the runtime a cell.
func (t *TypedGen) strDecls(b *strings.Builder) {
	if len(t.strs) == 0 {
		return
	}
	fmt.Fprintf(b, "// %[1]s holds a value of a string node type as the offsets of its match, or as the match cell that stands\n// for them: the one that the memo entry of a rule handed out, or on reader input the one made at the match.\ntype %[1]s struct {\n\tstart, end int\n\tc          *%[2]s.TMatch\n}\n\n", strType, libAlias)
	for _, name := range t.strNames() {
		// The node comes from the storage of the published string nodes, as publication's copy of a match
		// cell does (TMatchAs).
		fmt.Fprintf(b, "// %[4]s returns the %[1]s node of the input between the offsets of o: the published node of their\n// match cell, or a new node if they have none.\nfunc %[4]s(p *TParser, o %[2]s) *%[3]s {\n\tif o.c != nil {\n\t\treturn TMatchAs[%[3]s](p.Ext, o.c)\n\t}\n\tv := p.Ext.(*tslabs).TAllocMatch()\n\tv.Value = p.Text(o.start, o.end)\n\tv.Span = Span{Start: p.At(o.start), End: p.At(o.end)}\n\treturn TNodeAs[%[3]s](v)\n}\n\n", name, strType, t.strRef(name), strHelper("tstr", name))
		typ := ""
		if c := t.cellType("m", name); c != "" {
			typ = "\t" + c + "\n"
		}
		fmt.Fprintf(b, "// %[4]s returns the match cell of the runtime of the %[1]s value of the offsets o: their match cell, or a\n// new cell if they have none.\nfunc %[4]s(p *TParser, o %[2]s) any {\n\tif o.c != nil {\n\t\treturn o.c\n\t}\n\tm := p.%[5]s(o.start, o.end, p.Text(o.start, o.end), false)\n%[3]s\treturn m\n}\n\n", name, strType, typ, strHelper("tbox", name), t.G.offsetsCellMethod())
		off, read, cell := strHelper("toff", name), strHelper("tread", name), strHelper("tcell", name)
		fmt.Fprintf(b, "// %[1]s returns the %[2]s value of the input between the offsets start and end: the offsets, or on reader\n// input the match cell.\nfunc %[1]s(p *TParser, start, end int) %[3]s {\n\tif p.Stream != nil {\n\t\treturn %[4]s(start, end, p)\n\t}\n\treturn %[3]s{start: start, end: end}\n}\n\n", off, name, strType, read)
		fmt.Fprintf(b, "func %s(start, end int, p *TParser) %s {\n\treturn %s(start, end, p, p.Text(start, end))\n}\n\n", read, strType, cell)
		fmt.Fprintf(b, "// %[1]s returns the %[2]s value of the match of text between the offsets start and end, as its match cell.\n//\n//go:noinline\nfunc %[1]s(start, end int, p *TParser, text string) %[3]s {\n\tm := p.%[4]s(start, end, text, false)\n%[5]s\treturn %[3]s{c: m}\n}\n\n", cell, name, strType, t.G.offsetsCellMethod(), typ)
		if t.strLits[name] {
			fmt.Fprintf(b, "// %[1]s is %[2]s for the match of a literal, whose text is its constant.\nfunc %[1]s(p *TParser, start, end int, text string) %[3]s {\n\tif p.Stream != nil {\n\t\treturn %[4]s(start, end, p, text)\n\t}\n\treturn %[3]s{start: start, end: end}\n}\n\n", strHelper("tlit", name), off, strType, cell)
		}
	}
	for _, reg := range slices.Sorted(maps.Keys(t.joins)) {
		t.joinDecls(b, reg, t.joins[reg])
	}
	for _, up := range slices.SortedFunc(maps.Keys(t.joinUps), func(x, y [2]string) int { return strings.Compare(x[0]+" "+x[1], y[0]+" "+y[1]) }) {
		fmt.Fprintf(b, "// %[1]s returns x as a value of the join %[3]s, which holds that of x.\nfunc %[1]s(x %[2]s) %[4]s {\n\tv, _ := any(x.v).(%[3]s)\n\treturn %[4]s{x.start, x.end, x.c, v}\n}\n\n", t.joinUp(up[0], up[1]), up[1], t.joins[up[0]].goType, up[0])
	}
}

// joinDecls writes the register type reg of the held join j and its helpers. A register holds the offsets of the
// match of a string node, of which no node is made yet, or the match cell that stands for them, as tstr does, and
// a nil pointer of the node's type as its value v, which marks them and their node type: a value of a string node
// type is never a nil pointer otherwise. Any other value of the join is v. Each helper tells the two apart by the
// type of v, so the register is no larger than the offsets and the value. A memo hit and a match in reader input
// set the cell and not the offsets, so whatever reads a register takes the text and the range of the cell if there
// is one.
func (t *TypedGen) joinDecls(b *strings.Builder, reg string, j *heldJoin) {
	cases := func(f func(name string) string) string {
		var c strings.Builder
		for _, name := range j.strs {
			fmt.Fprintf(&c, "\tcase *%s:\n\t\tif v == nil {\n%s\t\t}\n", t.ref(name), f(name))
		}
		return c.String()
	}
	o := strType + "{int(x.start), int(x.end), x.c}"
	fmt.Fprintf(b, "// %[1]s holds a value of the join %[2]s: the offsets of the match of a string node, of which no node is made\n// yet, with a nil pointer of the node's type as v, or another value v.\ntype %[1]s struct {\n\tstart, end int32\n\tc          *%[3]s.TMatch\n\tv          %[2]s\n}\n\n", reg, j.goType, libAlias)
	fmt.Fprintf(b, "// %s returns the value of x that a store keeps: the node of its offsets, or its value.\nfunc %[1]s(p *TParser, x %s) %s {\n\tswitch v := x.v.(type) {\n%s\t}\n\treturn x.v\n}\n\n", joinHelper("Node", reg), reg, j.goType, cases(func(name string) string {
		return fmt.Sprintf("\t\t\treturn tstr_%s(p, %s)\n", name, o)
	}))
	fmt.Fprintf(b, "// %s returns the value of the runtime of x: the match cell of its offsets, or its value.\nfunc %[1]s(p *TParser, x %s) any {\n\tswitch v := x.v.(type) {\n%s\t}\n\treturn x.v\n}\n\n", joinHelper("Box", reg), reg, cases(func(name string) string {
		return fmt.Sprintf("\t\t\treturn tbox_%s(p, %s)\n", name, o)
	}))
	if !j.memo {
		return
	}
	var hits strings.Builder
	for _, name := range j.strs {
		fmt.Fprintf(&hits, "\t\tcase %s:\n\t\t\treturn %s{c: c, v: (*%s)(nil)}\n", t.G.nodeTypeID(name), reg, t.ref(name))
	}
	fmt.Fprintf(b, "// %s returns the value of a memo entry of a rule of the join: the offsets that its match cell stands for, or\n// its value.\nfunc %[1]s(v any) %s {\n\tif c, ok := v.(*%s.TMatch); ok {\n\t\tswitch c.Nt {\n%s\t\t}\n\t}\n\treturn %[2]s{v: v.(%[5]s)}\n}\n\n", joinHelper("Hit", reg), reg, libAlias, hits.String(), j.goType)
	fmt.Fprintf(b, "// %s returns what the memo entry of a rule of the join keeps of x: the match cell of its offsets, which it\n// makes if no memo entry handed them out, or its value.\nfunc %[1]s(p *TParser, x *%s) any {\n\tswitch v := x.v.(type) {\n%s\t}\n\treturn x.v\n}\n\n", joinHelper("Memo", reg), reg, cases(func(name string) string {
		return fmt.Sprintf("\t\t\tif x.c == nil {\n\t\t\t\tx.c = p.%s(int(x.start), int(x.end), p.Text(int(x.start), int(x.end)), false)\n\t\t\t\tx.c.Nt = %s\n\t\t\t}\n\t\t\treturn x.c\n", t.G.offsetsCellMethod(), t.G.nodeTypeID(name))
	}))
}
