package print

import (
	"fmt"
	"slices"
	"sort"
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
	// boxes is set for a helper of crossing, which returns a box as it is.
	boxes bool
}

// vhelpers registers helpers by the Go type they produce.
type vhelpers struct {
	names map[string]string
	order []vhelper
}

func (h *vhelpers) get(prefix, key string, x types.Ty) string {
	return h.add(prefix, key, vhelper{x: x})
}

// add returns the name of the helper registered under key, which is v with a new name if there is none.
func (h *vhelpers) add(prefix, key string, v vhelper) string {
	if h.names == nil {
		h.names = map[string]string{}
	}
	if name, ok := h.names[key]; ok {
		return name
	}
	v.name = fmt.Sprintf("%s%d", prefix, len(h.order))
	h.names[key] = v.name
	h.order = append(h.order, v)
	return v.name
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
	return t.dhelpers.get("tv", key, x)
}

// crossing returns a Go expression of the static type of x converting v, a value of the runtime that a register
// of that type takes during the parse (tval.OpUnbox). It converts as dconv does, except that the box of a struct
// stays the box: a rule that takes a value may still fail, and publishing the struct is a step of the result, which
// makes the lists of the boxes that it reaches and of no others. The register holds the box as it holds one that
// typed code made.
func (t *TypedGen) crossing(x types.Ty, v, a string) string {
	u, ok := x.(types.JoinTy)
	if _, declared := t.Joins[x.String()]; !ok || !declared || !slices.ContainsFunc(u.Alts, t.heldStruct) {
		return t.dconv(x, v, a)
	}
	return t.dhelpers.add("tv", "boxes "+t.goType(x), vhelper{x: x, boxes: true}) + "(" + a + ", " + v + ")"
}

// heldStruct reports whether x is a struct type that has a box.
func (t *TypedGen) heldStruct(x types.Ty) bool {
	s, ok := x.(types.NamedTy)
	return ok && s.Kind == 's' && t.held(s)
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
			fmt.Fprintf(b, "\tif astIsNil(v) {\n\t\treturn nil\n\t}\n\tx := %s\n\treturn &x\n", t.conv(x.Elem, "v"))
		case types.TupleTy:
			fmt.Fprintf(b, "\tvar out %s\n\tn := astNode(v)\n\tif n == nil {\n\t\treturn out\n\t}\n", g)
			for i, e := range x.Elems {
				fmt.Fprintf(b, "\tout.E%d = %s\n", i, t.conv(e, fmt.Sprintf("astKid(n, %d)", i)))
			}
			b.WriteString("\treturn out\n")
		case types.NodeTy:
			fmt.Fprintf(b, "\tn := astNode(v)\n\tif n == nil || n.Type() == \"error\" {\n\t\treturn nil\n\t}\n\tout := &%s{%s}\n", g[1:], t.rangeLit("Span{Start: int32(n.Start()), End: int32(n.End())}"))
			switch value := x.Value.(type) {
			case types.BasicTy:
				if value == types.TyString {
					b.WriteString("\tout.Value = n.Text()\n")
				} else {
					fmt.Fprintf(b, "\tout.Value = %s\n", t.conv(value, "a.nodeValue(n)"))
				}
			case types.TupleTy, types.ListTy:
				fmt.Fprintf(b, "\tout.Value = %s\n", t.conv(value, "n"))
			default:
				fmt.Fprintf(b, "\tout.Value = %s\n", t.conv(value, "a.nodeValue(n)"))
			}
			b.WriteString("\treturn out\n")
		}
		b.WriteString("}\n\n")
	}
	return wrote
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
			fmt.Fprintf(b, "\tif v == nil {\n\t\treturn nil\n\t}\n\tx := %s\n\treturn &x\n", t.dconv(x.Elem, "v", "a"))
		case types.TupleTy:
			fmt.Fprintf(b, "\tvar out %s\n\tx, _ := v.(*TSeq)\n\tif x == nil {\n\t\tif x = TFlat(v); x == nil {\n\t\t\treturn out\n\t\t}\n\t}\n", g)
			for i, e := range x.Elems {
				fmt.Fprintf(b, "\tout.E%d = %s\n", i, t.dconv(e, fmt.Sprintf("TKid(x.Kids, %d)", i), "a"))
			}
			b.WriteString("\treturn out\n")
		case types.JoinTy:
			// A value of a struct member or a string node of a named member is converted directly
			// (joinDirectCases). Any other value converts to the unnamed node member of its kind
			// (joinKindCases), or to its public form, which is its member's value if the join has it.
			t.joinDirectCases(b, x, h.boxes)
			if kinds, open := common.JoinNodeMembers(x); len(kinds) == 0 || open {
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
				// A tuple or list node of a named node type, as the node it was converted from,
				// remembered so that the node converts to one value everywhere (as astConv does).
				g := t.ref(x.Name)
				fmt.Fprintf(b, "\tx := AsTval(v)\n\tif x == nil || x.TName() != %q {\n\t\treturn nil\n\t}\n\tif out, ok := a.named[x]; ok {\n\t\treturn out.(*%s)\n\t}\n", x.Name, g)
				remember := "\tif a.named == nil {\n\t\ta.named = map[any]any{}\n\t}\n\ta.named[x] = out\n"
				if t.held(x) {
					// The node can nest as deep as the input, so the conversion fills it later (TConversion).
					fmt.Fprintf(b, "\tout := astNew(&a.t%[1]s)\n%[2]s\ta.Later(&tfill_%[1]s{x, out})\n\treturn out\n}\n\n", x.Name, remember)
					fmt.Fprintf(b, "// tfill_%[1]s is the public form to of the node from, a %[1]s, which TFill fills.\ntype tfill_%[1]s struct {\n\tfrom TVal\n\tto *%[2]s\n}\n\nfunc (f *tfill_%[1]s) TFill(s any) {\n\ta := s.(*tslabs)\n\tif u := %[3]s; u != nil {\n\t\tf.to.TNode = *u\n\t}\n", x.Name, g, t.dconv(x.Underlying(), "f.from", "a"))
					break
				}
				fmt.Fprintf(b, "\tu := %s\n\tif u == nil {\n\t\treturn nil\n\t}\n\tout := astNew(&a.t%s)\n\tout.TNode = *u\n%s\treturn out\n", t.dconv(x.Underlying(), "v", "a"), x.Name, remember)
				break
			}
			fmt.Fprintf(b, "\tswitch x := v.(type) {\n\tcase *TSeq:\n\t\tif x.Typ == TypeTupleValue || x.Typ == TypeListValue {\n\t\t\treturn nil\n\t\t}\n\t\tout := &%s{%s}\n", g[1:], t.rangeLit("x.Span"))
			switch value := x.Value.(type) {
			case types.TupleTy, types.ListTy:
				fmt.Fprintf(b, "\t\tout.Value = %s\n", t.dconv(value, "x", "a"))
			default:
				if value != types.TyString {
					fmt.Fprintf(b, "\t\tout.Value = %s\n", t.dconv(value, "tnodeValue(x)", "a"))
				}
			}
			recovered := "*TError"
			if t.missing() {
				recovered = "*TError, *TMissing"
			}
			fmt.Fprintf(b, "\t\treturn out\n\tcase *TRun:\n\t\treturn %s(a, TFlat(x))\n", h.name)
			fmt.Fprintf(b, "\tcase %s:\n\t\treturn nil\n\tcase TVal:\n\t\tif x.TStruct() {\n\t\t\treturn nil\n\t\t}\n\t\ts, e := x.TSpan()\n\t\t_, _ = s, e\n\t\ttext, _ := x.TText()\n\t\t_ = text\n\t\tout := &%s{%s}\n", recovered, g[1:], t.rangeLit("Span{Start: int32(s), End: int32(e)}"))
			fmt.Fprintf(b, "\t\tout.Value = %s\n\t\treturn out\n\t}\n\treturn nil\n", t.dconv(x.Value, "text", "a"))
		}
		b.WriteString("}\n\n")
	}
	return wrote
}

// backHelper returns the name of the function converting a value of the value-model type x (a
// vrule, tuple, node or optional tuple) into a value of the typed library.
func (t *TypedGen) backHelper(x types.Ty) string {
	key := t.goType(x)
	if r, ok := x.(common.Vrule); ok {
		key = "rule " + r.Name
	}
	return t.bhelpers.get("tb", key, x)
}

// backRangedHelper returns the name of the function converting a tuple that a field holds into a value of the
// typed library, with the range that each list and tuple in it had where it was made (backRanged).
func (t *TypedGen) backRangedHelper(x types.Ty) string {
	key := "ranged " + t.goType(x)
	before := len(t.bhelpers.order)
	name := t.bhelpers.get("tbr", key, x)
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
			t.rangedHelper(b, h)
			continue
		}
		fmt.Fprintf(b, "func %s(v %s) any {\n", h.name, t.goType(h.x))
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
				b.WriteString("\treturn nil\n")
			}
		}
		b.WriteString("}\n\n")
	}
	return wrote
}

// joinDirectCases writes the conversions of the values of the join u that need no lookup: a struct value of a
// member is its own public form, the box of one gives its struct, or itself if boxes is set (crossing), and a string
// node of a named member is converted by the member's helper, as the registered public form of its node type
// (TPubIn) converts it. Any other value falls through.
func (t *TypedGen) joinDirectCases(b *strings.Builder, u types.JoinTy, boxes bool) {
	var structs, nodes []string
	for _, m := range u.Alts {
		switch m := m.(type) {
		case types.NamedTy:
			if m.Kind == 's' {
				if boxes && t.held(m) {
					structs = append(structs, fmt.Sprintf("\tcase *%s:\n\t\treturn x\n", boxName(m.Name)))
				} else if t.held(m) {
					structs = append(structs, fmt.Sprintf("\tcase *%s:\n\t\treturn %s(a, x)\n", boxName(m.Name), boxConv(m.Name)))
				} else {
					structs = append(structs, fmt.Sprintf("\tcase %s:\n\t\treturn x\n", t.goType(m)))
				}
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
	b.WriteString(strings.Join(structs, ""))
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
