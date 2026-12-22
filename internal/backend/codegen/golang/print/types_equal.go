package print

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/types"
)

// equalAnyName is the function of the types package that compares two values of the types package
// whose Go type is an interface (any, a join, ErrorValue) by their dynamic types (equalMethods).
const equalAnyName = "tequalAny"

// equalMethods writes the comparison of the values of the types package that a growth of left
// recursion makes when it compares a step's result with the recorded one (spec/runtime/parsing.md,
// Evaluations of Rules): the method TEqual of each struct type, which the typed library calls
// (libgo's valuesEqual), a helper for each Go type that a field holds, and equalAnyName for the
// interfaces. The comparison is that of the nodes the values convert to (nodesEqualAt): two values
// that are one value are equal without a look inside; each other pair of composites (a struct, a
// node, a list, a tuple, an error or a missing value) counts one toward the cap of *budget pairs
// before its parts compare; ints, strings and bools compare by ==. A node of a named node type and
// the node it embeds are one composite, as a node and its value are.
//
// An unset field (nil) is equal only to an unset field and counts nothing, as a field a node does
// not have. A value of a type the package does not declare is equal to no other value, which only
// evaluates again what the parse could have reused.
func (t *TypedGen) equalMethods(b *strings.Builder) {
	for _, name := range t.structs {
		fmt.Fprintf(b, "func (v *%[1]s) TEqual(o any, budget *int) bool {\n\tw, ok := o.(*%[1]s)\n\treturn ok && %[2]s(v, w, budget)\n}\n\n",
			name, t.equalHelper(types.NamedTy{Name: name, Kind: 's'}))
	}
	t.equalAny(b)
	for done := 0; done < len(t.ehelpers.order); done++ {
		t.equalHelperBody(b, t.ehelpers.order[done])
	}
}

// equalAny writes equalAnyName: the comparison of the values that the public form of a value of the
// typed library has (TPubIn), by their dynamic types.
func (t *TypedGen) equalAny(b *strings.Builder) {
	fmt.Fprintf(b, `// %s compares two values of a field of an interface type, at most *budget pairs of composites
// (TEqual).
func %[1]s(a, b any, budget *int) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case int:
		y, ok := b.(int)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case []any:
		y, ok := b.([]any)
		return ok && tequalAnys(x, y, true, budget)
`, equalAnyName)
	b.WriteString(`	case *Error:
		y, ok := b.(*Error)
		if x == y {
			return true
		}
		if !ok || x == nil || y == nil {
			return false
		}
		if *budget--; *budget < 0 {
			return false
		}
		return x.Start == y.Start && x.End == y.End && x.Message == y.Message
`)
	cases := []types.Ty{types.NodeTy{Value: types.TyString}, types.NodeTy{Value: types.TyAny}}
	if t.missing() {
		cases = append(cases, types.TyMissing)
	}
	for _, name := range t.structs {
		cases = append(cases, types.NamedTy{Name: name, Kind: 's'})
	}
	for _, name := range t.NodeTypes {
		if n, ok := t.G.Prog.Check.NodeTypeOf(name); ok {
			cases = append(cases, n)
		}
	}
	for _, c := range cases {
		g := t.goType(c)
		fmt.Fprintf(b, "\tcase %[1]s:\n\t\ty, ok := b.(%[1]s)\n\t\treturn ok && %[2]s(x, y, budget)\n", g, t.equalHelperOf(c, g))
	}
	b.WriteString(`	}
	return false
}

// tequalAnys compares the elements of two lists or tuples of values of interface types; the pair
// counts toward *budget if count is set (TEqual).
func tequalAnys(a, b []any, count bool, budget *int) bool {
	if len(a) != len(b) || (a == nil) != (b == nil) {
		return false
	}
	if len(a) > 0 && &a[0] == &b[0] {
		return true
	}
	if count {
		if *budget--; *budget < 0 {
			return false
		}
	}
	for i := range a {
		if !` + equalAnyName + `(a[i], b[i], budget) {
			return false
		}
	}
	return true
}

`)
}

// equalExpr returns a Go expression that reports whether a and b, expressions of the Go type of
// ty, are equal, comparing at most *budget pairs of composites.
func (t *TypedGen) equalExpr(ty types.Ty, a, b string) string {
	ty = t.equalType(ty)
	if bt, ok := ty.(types.BasicTy); ok && (bt == types.TyInt || bt == types.TyString || bt == types.TyBool) {
		return a + " == " + b
	}
	return t.equalHelper(ty) + "(" + a + ", " + b + ", budget)"
}

// equalType returns the type whose Go type is that of ty and whose structure equalHelperBody
// compares: rules resolve to their value types, an optional value whose Go type is that of its
// element to the element, a join of one Go type to its first member.
func (t *TypedGen) equalType(ty types.Ty) types.Ty {
	for {
		switch x := ty.(type) {
		case common.Vrule:
			ty = t.Vres[x.Name]
			continue
		case types.OptTy:
			if optKind(t.goType(x.Elem)) == "" {
				ty = x.Elem
				continue
			}
		case types.JoinTy:
			if _, named := t.Joins[x.String()]; !named {
				if _, ok := t.joinGoType(x); ok && len(x.Alts) > 0 {
					ty = x.Alts[0]
					continue
				}
			}
		}
		return ty
	}
}

// equalHelper returns the name of the function that compares two values of the Go type of ty.
func (t *TypedGen) equalHelper(ty types.Ty) string {
	ty = t.equalType(ty)
	return t.equalHelperOf(ty, t.goType(ty))
}

// equalHelperOf is equalHelper for the type ty of Go type g.
func (t *TypedGen) equalHelperOf(ty types.Ty, g string) string {
	if t.equalInterface(ty, g) {
		return equalAnyName
	}
	return t.ehelpers.get("te", g, ty)
}

// equalInterface reports whether the Go type g of ty is an interface, whose values compare by their
// dynamic types (equalAnyName).
func (t *TypedGen) equalInterface(ty types.Ty, g string) bool {
	switch x := ty.(type) {
	case types.BasicTy:
		return x != types.TyErr || t.missing()
	case types.JoinTy:
		return true
	}
	return g == "any"
}

// equalHelperBody writes the helper h of equalHelper.
func (t *TypedGen) equalHelperBody(b *strings.Builder, h vhelper) {
	fmt.Fprintf(b, "func %s(a, b %s, budget *int) bool {\n", h.name, t.goType(h.x))
	// ref starts the comparison of two pointers: one value, or an unset one, or one more pair.
	const ref = "\tif a == b {\n\t\treturn true\n\t}\n\tif a == nil || b == nil {\n\t\treturn false\n\t}\n"
	const count = "\tif *budget--; *budget < 0 {\n\t\treturn false\n\t}\n"
	span := func(a, b string) string {
		if t.spanless() {
			return ""
		}
		return fmt.Sprintf("\tif %[1]s.Start != %[2]s.Start || %[1]s.End != %[2]s.End {\n\t\treturn false\n\t}\n", a, b)
	}
	switch x := h.x.(type) {
	case types.BasicTy: // error in a grammar without #missing: *Error
		fmt.Fprintf(b, "%s%s\treturn a.Start == b.Start && a.End == b.End && a.Message == b.Message\n", ref, count)
	case types.NamedTy:
		if x.Kind == 'c' {
			fmt.Fprintf(b, "%s%s\treturn a.Start == b.Start && a.End == b.End && a.Expected == b.Expected && a.Message == b.Message\n", ref, count)
			break
		}
		b.WriteString(ref + count + span("a", "b"))
		for _, f := range t.Info.Fields[x.Name] {
			if !t.representable(f.T) {
				continue // a function, which no value holds
			}
			fg := t.fieldGo(f.Name)
			fmt.Fprintf(b, "\tif !(%s) {\n\t\treturn false\n\t}\n", t.equalExpr(f.T, "a."+fg, "b."+fg))
		}
		b.WriteString("\treturn true\n")
	case types.NodeTy:
		b.WriteString(ref)
		if x.Name != "" {
			// The node of a named node type is the node it embeds.
			u := x.Underlying()
			fmt.Fprintf(b, "\treturn %s(&a.TNode, &b.TNode, budget)\n", t.equalHelperOf(u, t.goType(u)))
			break
		}
		b.WriteString(count + span("a", "b"))
		fmt.Fprintf(b, "\treturn %s\n", t.equalValue(x.Value, "a.Value", "b.Value"))
	case types.RecordTy:
		b.WriteString(ref + count + span("a", "b"))
		fmt.Fprintf(b, "\treturn %s\n", t.equalValue(types.TyAny, "a.Value", "b.Value"))
	case types.ListTy:
		fmt.Fprintf(b, "\tif len(a) != len(b) || (a == nil) != (b == nil) {\n\t\treturn false\n\t}\n\tif len(a) == 0 && a == nil || len(a) > 0 && &a[0] == &b[0] {\n\t\treturn true\n\t}\n%s\treturn %s\n", count, t.equalElems(x.Elem, "a", "b"))
	case types.TupleTy:
		fmt.Fprintf(b, "%s\treturn %s\n", count, t.equalTuple(x, "a", "b"))
	case types.OptTy: // a pointer to an int, a string, a bool or a tuple
		fmt.Fprintf(b, "%s\treturn %s\n", ref, t.equalExpr(x.Elem, "*a", "*b"))
	default:
		b.WriteString("\treturn false\n")
	}
	b.WriteString("}\n\n")
}

// equalValue returns the comparison of the values a and b of a node of value type v, which the node
// is the composite of: their elements compare without another pair.
func (t *TypedGen) equalValue(v types.Ty, a, b string) string {
	switch x := t.equalType(v).(type) {
	case types.ListTy:
		return fmt.Sprintf("len(%[1]s) == len(%[2]s) && %[3]s", a, b, t.equalElems(x.Elem, a, b))
	case types.TupleTy:
		return t.equalTuple(x, a, b)
	case types.BasicTy:
		if x == types.TyAny || x == types.TyTop {
			// A string, or the []any of the elements of a tuple or list.
			return fmt.Sprintf("func() bool {\n\t\tif x, ok := %[1]s.([]any); ok {\n\t\t\ty, ok := %[2]s.([]any)\n\t\t\treturn ok && tequalAnys(x, y, false, budget)\n\t\t}\n\t\treturn %[3]s(%[1]s, %[2]s, budget)\n\t}()", a, b, equalAnyName)
		}
	}
	return t.equalExpr(v, a, b)
}

// equalElems returns the comparison of the elements of the slices a and b of equal lengths.
func (t *TypedGen) equalElems(elem types.Ty, a, b string) string {
	return fmt.Sprintf("func() bool {\n\t\tfor i := range %[1]s {\n\t\t\tif !(%[3]s) {\n\t\t\t\treturn false\n\t\t\t}\n\t\t}\n\t\treturn true\n\t}()",
		a, b, t.equalExpr(elem, a+"[i]", b+"[i]"))
}

// equalTuple returns the comparison of the elements of the tuples a and b.
func (t *TypedGen) equalTuple(x types.TupleTy, a, b string) string {
	if len(x.Elems) == 0 {
		return "true"
	}
	parts := make([]string, len(x.Elems))
	for i, e := range x.Elems {
		parts[i] = "(" + t.equalExpr(e, fmt.Sprintf("%s.E%d", a, i), fmt.Sprintf("%s.E%d", b, i)) + ")"
	}
	return strings.Join(parts, " && ")
}
