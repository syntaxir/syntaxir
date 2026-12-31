package print

import (
	"fmt"
	"maps"
	"sort"
	"strconv"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/types"
)

// Typed values of rules in the value model.
//
// A rule without a declared type has the Go type of its value in the value model
// (Program.valueTypes); a rule with a declared type has the Go type of its declared type:
//
//   - node[T] becomes *TNode[T'], with T' the Go type of T (TNode[any] for an unknown T);
//   - a tuple (A, B, ...) becomes TupleN[A', B', ...], a generic struct with the fields E0, E1, ...,
//     and the unit () becomes Unit;
//   - a reference to another rule becomes the Go type of that rule, and error becomes *Error.
//
// A reference that closes a cycle of rules becomes any, as do joins whose arguments have different
// Go types.

// vhelper is a generated helper that converts or clones values of one Go type.
type vhelper struct {
	name string
	x    types.Ty
	// ranged is set for a helper of back that takes the ranges of the lists and tuples that a field holds
	// from a cursor (see sxirRangeCursor).
	ranged bool
}

// vhelpers registers helpers by the Go type they produce.
type vhelpers struct {
	names map[string]string
	order []vhelper
}

func (h *vhelpers) get(prefix, key string, x types.Ty) string {
	if h.names == nil {
		h.names = map[string]string{}
	}
	if name, ok := h.names[key]; ok {
		return name
	}
	name := fmt.Sprintf("%s%d", prefix, len(h.order))
	h.names[key] = name
	h.order = append(h.order, vhelper{name: name, x: x})
	return name
}

// ruleType returns the type that selects the Go type of the values of rule r: its declared type, or
// a vrule for a rule whose Go type comes from its value type.
func (t *TypedGen) ruleType(r *common.Rule) types.Ty {
	return t.RuleRef(r.Name)
}

// tupleType returns the Go type of a tuple, recording the tuple types to declare.
func (t *TypedGen) tupleType(x types.TupleTy) string {
	if len(x.Elems) == 0 {
		t.unitUsed = true
		return "Unit"
	}
	t.tupleSizes[len(x.Elems)] = true
	elems := make([]string, len(x.Elems))
	for i, e := range x.Elems {
		elems[i] = t.goType(e)
	}
	return fmt.Sprintf("Tuple%d[%s]", len(x.Elems), strings.Join(elems, ", "))
}

// ruleTypeKey is a rule and the package in whose source its Go type is written (TypedGen.inTypes).
type ruleTypeKey struct {
	rule    string
	inTypes bool
}

// ruleType is the Go type of the value of a rule, with the sizes of the tuple types that it names and whether it
// names Unit.
type ruleType struct {
	text  string
	sizes map[int]bool
	unit  bool
}

// ruleGoType returns the Go type of the value of the rule name, and declares the tuple types it names. The type is
// written once for each rule, however many paths lead to it.
func (t *TypedGen) ruleGoType(name string) string {
	key := ruleTypeKey{name, t.inTypes}
	r := t.ruleTypes[key]
	if r == nil {
		sizes, unit := t.tupleSizes, t.unitUsed
		t.tupleSizes, t.unitUsed = map[int]bool{}, false
		r = &ruleType{text: t.goType(t.Vres[name])}
		r.sizes, r.unit = t.tupleSizes, t.unitUsed
		t.tupleSizes, t.unitUsed = sizes, unit
		if t.ruleTypes == nil {
			t.ruleTypes = map[ruleTypeKey]*ruleType{}
		}
		t.ruleTypes[key] = r
	}
	maps.Copy(t.tupleSizes, r.sizes)
	t.unitUsed = t.unitUsed || r.unit
	return r.text
}

// joinGoType returns the Go type shared by the arguments of a join, if they have one.
// The tuple types of the arguments are declared only if the join has their Go type.
func (t *TypedGen) joinGoType(x types.JoinTy) (string, bool) {
	sizes, unit := map[int]bool{}, t.unitUsed
	for n := range t.tupleSizes {
		sizes[n] = true
	}
	common := ""
	for _, a := range x.Alts {
		g := t.goType(a)
		if common != "" && g != common {
			t.tupleSizes, t.unitUsed = sizes, unit
			return "", false
		}
		common = g
	}
	return common, common != ""
}

// tupleDecls writes the declarations of the tuple types used.
func (t *TypedGen) tupleDecls(b *strings.Builder) {
	if t.unitUsed {
		b.WriteString("// Unit is the value of the empty tuple ().\ntype Unit struct{}\n\n")
	}
	var sizes []int
	for n := range t.tupleSizes {
		sizes = append(sizes, n)
	}
	sort.Ints(sizes)
	for _, n := range sizes {
		params := make([]string, n)
		fields := make([]string, n)
		for i := range params {
			params[i] = fmt.Sprintf("E%d", i)
			fields[i] = fmt.Sprintf("\tE%d E%d\n", i, i)
		}
		fmt.Fprintf(b, "// Tuple%d is a tuple of %d elements.\ntype Tuple%d[%s any] struct {\n%s}\n\n", n, n, n, strings.Join(params, ", "), strings.Join(fields, ""))
	}
}

// vconvHelper returns the name of the astConv method converting a value of the value-model type x
// (a vrule, tuple, node or optional tuple) from a node.
func (t *TypedGen) vconvHelper(x types.Ty) string {
	key := t.goType(x)
	if r, ok := x.(common.Vrule); ok {
		key = "rule " + r.Name
	}
	return t.nhelpers.get("v", key, x)
}

// vdconvHelper returns the name of the function converting a value of the typed library.
func (t *TypedGen) vdconvHelper(x types.Ty) string {
	key := t.goType(x)
	if r, ok := x.(common.Vrule); ok {
		key = "rule " + r.Name
	}
	return t.dhelpers.get(convFuncs, key, x)
}

// nodeHelpers writes the pending astConv helpers, and reports whether it wrote any.
func (t *TypedGen) nodeHelpers(b *strings.Builder, done *int) bool {
	wrote := false
	for ; *done < len(t.nhelpers.order); *done++ {
		wrote = true
		h := t.nhelpers.order[*done]
		g := t.goType(h.x)
		fmt.Fprintf(b, "func (a *astConv) %s(v any) %s {\n\ta.step()\n", h.name, g)
		switch x := h.x.(type) {
		case common.Vrule:
			fmt.Fprintf(b, "\treturn %s\n", t.conv(t.Vres[x.Name], "v"))
		case types.OptTy:
			fmt.Fprintf(b, "\tif astIsNil(v) {\n\t\treturn nil\n\t}\n\tx := %s\n\ta.extra += uint64(unsafe.Sizeof(x))\n\treturn &x\n", t.conv(x.Elem, "v"))
		case types.TupleTy:
			fmt.Fprintf(b, "\tvar out %s\n\tn := astNode(v)\n\tif n == nil {\n\t\treturn out\n\t}\n", g)
			for i, e := range x.Elems {
				fmt.Fprintf(b, "\tout.E%d = %s\n", i, t.conv(e, fmt.Sprintf("astKid(n, %d)", i)))
			}
			b.WriteString("\treturn out\n")
		case types.NodeTy:
			fmt.Fprintf(b, "\tn := astNode(v)\n\tif n == nil || n.Type() == \"error\" {\n\t\treturn nil\n\t}\n\tif v, ok := a.%[3]sNodes[RefOf(n)]; ok {\n\t\treturn v\n\t}\n\tout := &%[1]s{%[2]s}\n\ta.extra += uint64(unsafe.Sizeof(*out))\n\tif a.%[3]sNodes == nil {\n\t\ta.%[3]sNodes = make(map[NodeRef]%[4]s)\n\t}\n\ta.%[3]sNodes[RefOf(n)] = out\n", g[1:], t.rangeLit("Span{Start: int32(n.Start()), End: int32(n.End())}"), h.name, g)
			fmt.Fprintf(b, "\tout.Value = %s\n", t.nodeValueConv(x))
			b.WriteString("\treturn out\n")
		}
		b.WriteString("}\n\n")
	}
	return wrote
}

// nodeValueConv returns the Go expression that converts the value of the node n, which the converter has as a
// *StoredNode, by the node type x.
func (t *TypedGen) nodeValueConv(x types.NodeTy) string {
	switch value := x.Value.(type) {
	case types.BasicTy:
		switch value {
		case types.TyString:
			return "n.Text()"
		case types.TyTop, types.TyAny:
			return "a.nodeValue(n)"
		}
	}
	if _, ok := t.elemsOf(x.Value); ok {
		// a.nodeValue would convert the elements already, as values without a static type.
		return t.conv(x.Value, "n")
	}
	return t.conv(x.Value, "a.nodeValue(n)")
}

// elemsOf returns the tuple or list type whose elements a node with a value of type x holds, and whether it is of
// one: x itself, the element of an optional type, or the first member of a join whose members share a Go type. The
// value of such a node is read from the node itself.
func (t *TypedGen) elemsOf(x types.Ty) (types.Ty, bool) {
	switch x := x.(type) {
	case types.TupleTy, types.ListTy:
		return x, true
	case types.OptTy:
		return t.elemsOf(x.Elem)
	case common.Vrule:
		return t.elemsOf(t.Vres[x.Name])
	case types.JoinTy:
		if _, ok := t.joinGoType(x); ok {
			return t.elemsOf(x.Alts[0])
		}
	}
	return nil, false
}

// typedHelpers writes the pending typed library helpers, and reports whether it wrote any.
func (t *TypedGen) typedHelpers(b *strings.Builder, done *int) bool {
	wrote := false
	for ; *done < len(t.dhelpers.order); *done++ {
		wrote = true
		h := t.dhelpers.order[*done]
		g := t.goType(h.x)
		fmt.Fprintf(b, "func %s(a *tslabs, v any) %s {\n", h.name, g)
		if _, join := h.x.(types.JoinTy); !join {
			// The choice of a join's member is no step of the conversion: its member's conversion
			// charges as the member's own does.
			b.WriteString("\ta.spend()\n")
		}
		switch x := h.x.(type) {
		case common.Vrule:
			fmt.Fprintf(b, "\treturn %s\n", t.dconv(t.Vres[x.Name], "v", "a"))
		case types.OptTy:
			fmt.Fprintf(b, "\tif v == nil {\n\t\treturn nil\n\t}\n\tx := %s\n\ta.extra += uint64(unsafe.Sizeof(x))\n\treturn &x\n", t.dconv(x.Elem, "v", "a"))
		case types.TupleTy:
			fmt.Fprintf(b, "\tvar out %s\n\tx, _ := v.(*TSeq)\n\tif x == nil {\n\t\treturn out\n\t}\n", g)
			for i, e := range x.Elems {
				fmt.Fprintf(b, "\tout.E%d = %s\n", i, t.dconv(e, fmt.Sprintf("TKid(x.Kids, %d)", i), "a"))
			}
			b.WriteString("\treturn out\n")
		case types.JoinTy:
			// A value of a struct member or a string node of a named member is converted directly
			// (joinDirectCases). Any other value converts to the unnamed node member of its kind
			// (joinKindCases), or to its public form, which is its member's value if the join has it.
			t.joinDirectCases(b, x)
			kinds, open := common.JoinNodeMembers(x)
			if open {
				t.joinOpenCases(b, x, g)
			}
			if len(kinds) == 0 || open {
				fmt.Fprintf(b, "\treturn TAs[%s](%s)\n", g, t.tpub("v", "a"))
				break
			}
			b.WriteString("\tx := AsTval(v)\n\tif x == nil {\n\t\treturn nil\n\t}\n\tswitch x.TName() {\n")
			t.joinKindCases(b, x, func(m types.NodeTy) string { return t.dconv(m, "v", "a") })
			fmt.Fprintf(b, "\t}\n\treturn TAs[%s](%s)\n", g, t.tpub("v", "a"))
		case types.NodeTy:
			if x.Name != "" && x.Value == types.TyString {
				// A string node of a named node type is its own public value (tmatchAs): the type is declared as
				// struct{ TNode[string] } in the types package, which the schema constant ties to this parser.
				g := t.ref(x.Name)
				if t.spanless() {
					// The cell is a TMatchV, or a TMatch whose range the public form leaves out (TMatchView); a value
					// that TBack made from a public node is a TMatchV in either.
					fmt.Fprintf(b, "\tswitch x := v.(type) {\n\tcase *TMatchV:\n\t\tif x.Nt == %[1]s {\n\t\t\treturn TMatchAsV[%[2]s](%[3]s, a, x)\n\t\t}\n\tcase *TMatch:\n\t\tif x.Nt == %[1]s {\n\t\t\treturn TMatchView[%[2]s](a, x)\n\t\t}\n\t}\n\treturn nil\n", t.G.nodeTypeID(x.Name), g, hooksName)
					break
				}
				fmt.Fprintf(b, "\tx, _ := v.(*TMatch)\n\tif x == nil || x.Nt != %s {\n\t\treturn nil\n\t}\n\treturn TMatchAs[%s](a, x)\n", t.G.nodeTypeID(x.Name), g)
				break
			}
			if x.Name != "" {
				// A tuple or list node of a named node type embeds the node it was converted from, and is
				// remembered so that the node converts to one value everywhere (as astConv does).
				g := t.ref(x.Name)
				named := func(node string) string {
					return fmt.Sprintf("\tif x == nil || x.TName() != %q {\n\t\treturn nil\n\t}\n\tif out, ok := a.named[x]; ok {\n\t\treturn out.(*%s)\n\t}\n%s\tif a.named == nil {\n\t\ta.named = map[any]any{}\n\t}\n\ta.named[x] = out\n", x.Name, g, node)
				}
				if !holdsElems(x) {
					// The type is one of node[_] (libOK), whose node may also be a string node. The library counts the
					// depth of what it holds.
					fmt.Fprintf(b, "\tx := AsTval(v)\n%s\treturn out\n", named(fmt.Sprintf("\tu := %s\n\tif u == nil {\n\t\treturn nil\n\t}\n\tout := astNew(&a.t%s)\n\tout.TNode = *u\n", t.dconv(x.Underlying(), "v", "a"), x.Name)))
					break
				}
				fmt.Fprintf(b, "\tx, _ := v.(*TSeq)\n%s", named(fmt.Sprintf("\tout := astNew(&a.t%s)\n\tout.TNode = %s{%s}\n", x.Name, t.goType(x.Underlying())[1:], t.rangeLit("x.Span"))))
				value := t.dconv(x.Value, "x", "a")
				if t.nestingNodes()[x.Name] {
					fmt.Fprintf(b, "\tif !a.walk.Enter() {\n\t\ta.walk.Later(func() { out.TNode.Value = %[1]s })\n\t\treturn out\n\t}\n\tout.TNode.Value = %[1]s\n\ta.walk.Leave()\n\treturn out\n", value)
					break
				}
				fmt.Fprintf(b, "\tout.TNode.Value = %s\n\treturn out\n", value)
				break
			}
			fmt.Fprintf(b, "\tswitch x := v.(type) {\n\tcase *TSeq:\n\t\tif x.Typ == TypeTupleValue || x.Typ == TypeListValue {\n\t\t\treturn nil\n\t\t}\n\t\tout := &%s{%s}\n\t\ta.extra += uint64(unsafe.Sizeof(*out))\n", g[1:], t.rangeLit("x.Span"))
			if holdsElems(x) {
				fmt.Fprintf(b, "\t\tout.Value = %s\n", t.dconv(x.Value, "x", "a"))
			} else if x.Value != types.TyString {
				// libOK admits no node of another value, and dconv handles node[_].
				panic(fmt.Sprintf("gogen: a node of type %s in the typed library", x))
			}
			recovered := "*TError"
			if t.missing() {
				recovered = "*TError, *TMissing"
			}
			fmt.Fprintf(b, "\t\treturn out\n\tcase %s:\n\t\treturn nil\n\tcase TVal:\n\t\tif x.TStruct() {\n\t\t\treturn nil\n\t\t}\n\t\ts, e := x.TSpan()\n\t\t_, _ = s, e\n\t\ttext, _ := x.TText()\n\t\t_ = text\n\t\tout := &%s{%s}\n\t\ta.extra += uint64(unsafe.Sizeof(*out))\n", recovered, g[1:], t.rangeLit("Span{Start: int32(s), End: int32(e)}"))
			fmt.Fprintf(b, "\t\tout.Value = %s\n\t\treturn out\n\t}\n\treturn nil\n", t.dconv(x.Value, "text", "a"))
		}
		b.WriteString("}\n\n")
	}
	return wrote
}

// holdsElems reports whether the value of the node type x is written out as a tuple or a list.
func holdsElems(x types.NodeTy) bool {
	switch x.Value.(type) {
	case types.TupleTy, types.ListTy:
		return true
	}
	return false
}

// backHelper returns the name of the function converting a value of the value-model type x (a
// vrule, tuple, node or optional tuple) into a value of the typed library.
func (t *TypedGen) backHelper(x types.Ty) string {
	key := t.goType(x)
	if r, ok := x.(common.Vrule); ok {
		key = "rule " + r.Name
	}
	return t.bhelpers.get(backFuncs, key, x)
}

// backRangedHelper returns the name of the function converting a tuple that a field holds into a value of the
// typed library, with the range that each list and tuple in it had where it was made (backRanged).
func (t *TypedGen) backRangedHelper(x types.Ty) string {
	key := "ranged " + t.goType(x)
	before := len(t.bhelpers.order)
	name := t.bhelpers.get(backRangedFuncs, key, x)
	if len(t.bhelpers.order) > before {
		t.bhelpers.order[before].ranged = true
	}
	return name
}

// backHelpers writes the pending helpers of back, and reports whether it wrote any.
func (t *TypedGen) backHelpers(b *strings.Builder, done *int) bool {
	wrote := false
	for ; *done < len(t.bhelpers.order); *done++ {
		wrote = true
		h := t.bhelpers.order[*done]
		if h.ranged {
			t.nest = ""
			t.rangedHelper(b, h)
			continue
		}
		param := ""
		if len(t.nestingNodes()) > 0 {
			param = ", n " + libAlias + ".TNest"
		}
		t.nest = "n"
		fmt.Fprintf(b, "func %s(v %s%s) any {\n", h.name, t.goType(h.x), param)
		elems := func(x types.TupleTy, v string) string {
			kids := make([]string, len(x.Elems))
			for i, e := range x.Elems {
				kids[i] = t.back(e, fmt.Sprintf("%s.E%d", v, i))
			}
			return "[]any{" + strings.Join(kids, ", ") + "}"
		}
		switch x := h.x.(type) {
		case common.Vrule:
			fmt.Fprintf(b, "\treturn %s\n", t.back(t.Vres[x.Name], "v"))
		case types.OptTy:
			fmt.Fprintf(b, "\tif v == nil {\n\t\treturn nil\n\t}\n\treturn %s\n", t.back(x.Elem, "(*v)"))
		case types.TupleTy:
			if len(x.Elems) == 0 {
				b.WriteString("\treturn &rt.TSeq{Typ: rt.TypeTupleValue}\n")
			} else {
				fmt.Fprintf(b, "\treturn &rt.TSeq{Typ: rt.TypeTupleValue, Kids: %s}\n", elems(x, "v"))
			}
		case types.NodeTy:
			b.WriteString("\tif v == nil {\n\t\treturn nil\n\t}\n")
			if x.Name != "" && holdsElems(x) && t.nestingNodes()[x.Name] {
				t.nestedBack(b, x)
				continue
			}
			if x.Name != "" {
				fmt.Fprintf(b, "\treturn rt.TSetNodeType(%s, %s)\n}\n\n", t.back(x.Underlying(), "&v.TNode"), t.G.nodeTypeID(x.Name))
				continue
			}
			// The node of a parser generated with spanless-values has no range to give back. No action misses it: a
			// parser whose actions read a field that holds a node converts the Node tree, which has every range
			// (readsFields), and this one only moves such a node from field to field.
			span := t.rangeLit("v.Span")
			if span != "" {
				span += ", "
			}
			switch value := x.Value.(type) {
			case types.ListTy:
				fmt.Fprintf(b, "\tkids := make([]any, len(v.Value))\n\tfor i, x := range v.Value {\n\t\tkids[i] = %s\n\t}\n\treturn &rt.TSeq{%sTyp: \"list\", Kids: kids}\n", t.back(value.Elem, "x"), span)
			case types.TupleTy:
				if len(value.Elems) == 0 {
					fmt.Fprintf(b, "\treturn &rt.TSeq{%sTyp: \"tuple\"}\n", span)
				} else {
					fmt.Fprintf(b, "\treturn &rt.TSeq{%sTyp: \"tuple\", Kids: %s}\n", span, elems(value, "v.Value"))
				}
			default:
				// libOK admits no node of another value, and back handles the string node and node[_].
				panic(fmt.Sprintf("gogen: a node of type %s in the typed library", x))
			}
		}
		b.WriteString("}\n\n")
	}
	t.nest = ""
	return wrote
}

// nestedBack writes the rest of the helper of back for the type x of tuple or list nodes that nest: it leaves the
// elements of a node that is nested too deep for later. The elements are written twice, so that only such a node
// makes a closure.
func (t *TypedGen) nestedBack(b *strings.Builder, x types.NodeTy) {
	span, typ := t.rangeLit("v.Span"), "tuple"
	if span != "" {
		span += ", "
	}
	var size, fill string
	switch value := x.Value.(type) {
	case types.ListTy:
		size, typ = "len(v.Value)", "list"
		fill = fmt.Sprintf("for i, x := range v.Value {\nkids[i] = %s\n}\n", t.back(value.Elem, "x"))
	case types.TupleTy:
		size = strconv.Itoa(len(value.Elems))
		for i, e := range value.Elems {
			fill += fmt.Sprintf("kids[%d] = %s\n", i, t.back(e, fmt.Sprintf("v.Value.E%d", i)))
		}
	}
	fmt.Fprintf(b, "\tkids := make([]any, %s)\n\tif n, ok := n.Enter(); ok {\n%[2]s\t} else {\n\t\tn.Later(func(n rt.TNest) {\n%[2]s\t\t})\n\t}\n\treturn rt.TSetNodeType(&rt.TSeq{%[3]sTyp: %[4]q, Kids: kids}, %[5]s)\n}\n\n", size, fill, span, typ, t.G.nodeTypeID(x.Name))
}

// joinDirectCases writes the conversions of the values of the join u that need no lookup: a struct value of a
// member is its own public form, and a string node of a named member is converted by the member's helper, as the
// registered public form of its node type (TPubIn) converts it. Any other value falls through.
func (t *TypedGen) joinDirectCases(b *strings.Builder, u types.JoinTy) {
	var structs, nodes []string
	for _, m := range u.Alts {
		switch m := m.(type) {
		case types.NamedTy:
			if m.Kind == 's' {
				structs = append(structs, t.goType(m))
			}
		case types.NodeTy:
			if m.Name != "" && m.Value == types.TyString {
				nodes = append(nodes, fmt.Sprintf("\t\tcase %s:\n\t\t\treturn %s\n", t.G.nodeTypeID(m.Name), t.dconv(m, "v", "a")))
			}
		}
	}
	if len(structs) == 0 && len(nodes) == 0 {
		return
	}
	b.WriteString("\tswitch x := v.(type) {\n")
	for _, g := range structs {
		fmt.Fprintf(b, "\tcase %s:\n\t\treturn x\n", g)
	}
	if len(nodes) > 0 {
		cells := []string{"*TMatch"}
		if t.spanless() {
			cells = append(cells, "*TMatchV")
		}
		for _, cell := range cells {
			fmt.Fprintf(b, "\tcase %s:\n\t\tswitch x.Nt {\n%s\t\t}\n", cell, strings.Join(nodes, ""))
		}
	}
	b.WriteString("\t}\n")
}

// joinOpenCases writes the statements that convert a node to the member node[_] of the join u, whose Go type
// is g: every node but one of a named node type that is a member, whose public form the caller converts to,
// as it does a value that is no node. joinDirectCases has converted the string nodes of such members.
func (t *TypedGen) joinOpenCases(b *strings.Builder, u types.JoinTy, g string) {
	var named []string
	for _, m := range u.Alts {
		if n, ok := m.(types.NodeTy); ok && n.Name != "" && n.Value != types.TyString {
			named = append(named, strconv.Quote(n.Name))
		}
	}
	if len(named) > 0 {
		fmt.Fprintf(b, "\tif x, ok := v.(*TSeq); ok {\n\t\tswitch x.TName() {\n\t\tcase %s:\n\t\t\treturn TAs[%s](%s)\n\t\t}\n\t}\n", strings.Join(named, ", "), g, t.tpub("v", "a"))
	}
	fmt.Fprintf(b, "\tif n := %s; n != nil {\n\t\treturn n\n\t}\n", t.tpubNode("v", "a"))
}

// joinDirect reports whether the join u has members that joinDirectCases converts.
func joinDirect(u types.JoinTy) bool {
	for _, m := range u.Alts {
		switch m := m.(type) {
		case types.NamedTy:
			if m.Kind == 's' {
				return true
			}
		case types.NodeTy:
			if m.Name != "" && m.Value == types.TyString {
				return true
			}
		}
	}
	return false
}
