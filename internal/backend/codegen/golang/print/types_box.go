package print

import (
	"fmt"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/types"
)

// A run site shares the lists of its values (spec/runtime/parsing.md#run-sites), so a struct that held such a list
// in its Go type would copy a list that many others hold too, for each branch that makes one. A struct type with a
// field whose value can reach a list of a run site therefore has a box, tbox_T, that stands for the struct in a
// typed parse. Every other struct type, and so every one of a grammar without such a site, has none: its
// constructor converts each field. A box
// points to the struct of the types package, which has the range and the fields that are converted where the
// struct is made, and holds the other fields (held) as the values that the constructor was given. The conversion
// of the result makes the lists of the boxes that it reaches (TConversion in the library), and the result holds
// the structs alone.
//
// The box points to the struct rather than embedding it: the boxes come from chunks, so a result that pointed into
// a box would keep the boxes of its chunk, with the lists of failed branches. In a typed Document a box outlives
// the parse, whose memo holds it, and its struct is filled once and never written again.

// runLists returns the types of the elements of the lists that run sites share in a typed parse
// (core.Module.RunLists).
func (t *TypedGen) runLists() []types.Ty {
	if t.shared == nil {
		t.shared = []types.Ty{}
		for _, name := range []string{"typed", "insTyped"} {
			table := t.G.tables.Table(name)
			if table == nil {
				continue
			}
			for _, elem := range table.IR.M.RunLists {
				x, ok := elem.(types.Ty)
				if !ok {
					x = types.TyTop
				}
				t.shared = append(t.shared, x)
			}
		}
	}
	return t.shared
}

// sharesList reports whether a run site can share a list whose elements have the type elem.
func (t *TypedGen) sharesList(elem types.Ty) bool {
	return slices.ContainsFunc(t.runLists(), func(x types.Ty) bool { return t.mayMeet(elem, x) })
}

// mayMeet reports whether one value may have both of the types x and y. It tells apart the kinds of values
// (valueKinds) and no more, so it may report true of types that have no value in common.
func (t *TypedGen) mayMeet(x, y types.Ty) bool {
	a, b := map[string]bool{}, map[string]bool{}
	if t.valueKinds(x, a) || t.valueKinds(y, b) {
		return true
	}
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

// valueKinds adds the kinds of the values of type x to kinds, a kind for each struct type, and reports whether x
// may have values of any kind.
func (t *TypedGen) valueKinds(x types.Ty, kinds map[string]bool) bool {
	switch x := x.(type) {
	case types.BasicTy:
		switch x {
		case types.TyInt, types.TyString, types.TyBool, types.TyErr:
			kinds[x.String()] = true
			return false
		case types.TyNever:
			return false
		case types.TyNode:
			kinds["node"] = true
			return false
		}
		return true
	case types.NamedTy:
		if x.Kind != 's' {
			kinds[types.TyErr.String()] = true // a missing token is an error value
			return false
		}
		kinds["struct "+x.Name] = true
		return false
	case types.NodeTy, types.RecordTy:
		kinds["node"] = true
		return false
	case types.ListTy:
		kinds["list"] = true
		return false
	case types.TupleTy:
		kinds["tuple"] = true
		return false
	case types.OptTy:
		kinds["nil"] = true
		return t.valueKinds(x.Elem, kinds)
	case types.JoinTy:
		for _, a := range x.Alts {
			if t.valueKinds(a, kinds) {
				return true
			}
		}
		return false
	case common.Vrule:
		return t.valueKinds(t.Vres[x.Name], kinds)
	}
	return true
}

// hasBoxes reports whether some struct type has a box, so that the conversion of a result has something to fill.
func (t *TypedGen) hasBoxes() bool { return slices.ContainsFunc(t.structs, t.boxed) }

// boxed reports whether the struct type name has a box: whether one of its fields is held.
func (t *TypedGen) boxed(name string) bool {
	if t.boxes == nil {
		// The least set that holds every struct type with a held field: a field of a struct type is held if
		// the set holds the type.
		t.boxes = map[string]bool{}
		for grown := true; grown; {
			grown = false
			for _, s := range t.structs {
				if t.boxes[s] {
					continue
				}
				for _, f := range t.Info.Fields[s] {
					if t.held(f.T) {
						t.boxes[s], grown = true, true
						break
					}
				}
			}
		}
	}
	return t.boxes[name]
}

// held reports whether a field or an element of type x keeps the value of the parse until the conversion of the
// result: whether the value can reach a list that a run site shares, or a struct that has a box. A value of an
// open type (node, any or a record) can if a run site shares any list.
func (t *TypedGen) held(x types.Ty) bool {
	if len(t.runLists()) == 0 {
		return false
	}
	switch x := x.(type) {
	case types.BasicTy:
		return x == types.TyNode || x == types.TyAny || x == types.TyTop
	case types.RecordTy:
		return true
	case types.ListTy:
		return t.sharesList(x.Elem) || t.held(x.Elem)
	case types.NamedTy:
		return x.Kind == 's' && t.boxed(x.Name)
	case types.OptTy:
		return t.held(x.Elem)
	case types.NodeTy:
		if x.Name == "" {
			return t.held(x.Value)
		}
		// Within the value of a named node type, the types that it names carry no value. A type that is part
		// of its own value nests as deep as the input, as lists of lists do.
		if t.holding[x.Name] {
			return true
		}
		if t.holding == nil {
			t.holding = map[string]bool{}
		}
		t.holding[x.Name] = true
		defer delete(t.holding, x.Name)
		n, ok := t.G.Prog.Check.NodeTypeOf(x.Name)
		return !ok || t.held(n.Value)
	case common.Vrule:
		return t.held(t.Vres[x.Name])
	case types.TupleTy:
		for _, e := range x.Elems {
			if t.held(e) {
				return true
			}
		}
	case types.JoinTy:
		for _, a := range x.Alts {
			if t.held(a) {
				return true
			}
		}
	}
	return false
}

// boxName returns the name of the box of the struct type name.
func boxName(name string) string { return "tbox_" + name }

// boxConv returns the name of the function that returns the struct of a box of the struct type name.
func boxConv(name string) string { return "tpub_" + name }

// heldField returns the name of the field of the box that holds field i of the struct.
func heldField(i int) string { return fmt.Sprintf("h%d", i) }

// parseType returns the Go type in which a register of the static type x holds a value during the parse: a struct
// that has a box is the box, whose method set holds that of the struct, so that a join holds it as well.
func (t *TypedGen) parseType(x types.Ty) string {
	if x, ok := x.(types.NamedTy); ok && t.held(x) {
		return "*" + boxName(x.Name)
	}
	return t.goType(x)
}

// newStruct returns the statements that make the struct type name in a constructor, with the chunks a: v is the
// struct, and self, which newStruct returns too, the variable of the value of the parse, v itself or its box.
func (t *TypedGen) newStruct(name string) (stmts, self string) {
	v := fmt.Sprintf("\tv := astNew(&a.t%s)\n", name)
	if !t.boxed(name) {
		return v, "v"
	}
	return v + fmt.Sprintf("\tb := astNew(&a.b%[1]s)\n\tb.%[1]s = v\n", name), "b"
}

// setField returns the statements of a constructor that set field i of type x, of the Go name field, from the
// parameter value, a value of the parse.
func (t *TypedGen) setField(i int, field string, x types.Ty, value string) string {
	if t.held(x) {
		return fmt.Sprintf("\tb.%s = %s\n", heldField(i), value)
	}
	return fmt.Sprintf("\tv.%s = %s\n", field, t.dconv(x, value, "a"))
}

// setElems is setField for a list field that is given its elements. The constructor gathered them, each
// counted in units where it was pushed, and no other struct holds them: a list whose elements need no conversion
// is made at once, with the step of the list that the converter from a list value takes before those of the
// elements. The elements of any other list are held.
func (t *TypedGen) setElems(i int, field string, x types.ListTy, value, parser string) string {
	if t.held(x.Elem) {
		return fmt.Sprintf("\tb.%s = %s.NewListValue(%s)\n", heldField(i), parser, value)
	}
	return fmt.Sprintf("\ta.spend()\n\tv.%s = %s\n", field, t.elemsConv(x, value, "a"))
}

// setStatic is setField for a parameter of the static type x: a struct, a join of structs, or a list whose
// elements the rule gathered on its scratch stack (setElems).
func (t *TypedGen) setStatic(i int, field string, x types.Ty, value, parser string) string {
	if !t.held(x) {
		return fmt.Sprintf("\tv.%s = %s\n", field, value)
	}
	held := heldField(i)
	switch x := x.(type) {
	case types.ListTy:
		if t.held(x.Elem) {
			return fmt.Sprintf("\tb.%s = %s.NewListValue(%s)\n", held, parser, value)
		}
		return fmt.Sprintf("\tv.%s = %s\n", field, value)
	case types.NamedTy:
		// A nil box in an any would not be nil.
		return fmt.Sprintf("\tif %[2]s != nil {\n\t\tb.%[1]s = %[2]s\n\t}\n", held, value)
	}
	return fmt.Sprintf("\tb.%s = %s\n", held, value)
}

// elemType returns the Go type of an element of the scratch stack of a list of elements x: a held element is the
// value of the parse.
func (t *TypedGen) elemType(x types.Ty) string {
	if t.held(x) {
		return "any"
	}
	return t.goType(x)
}

// staticParam returns the Go type of a parameter of a constructor of the static type x (setStatic).
func (t *TypedGen) staticParam(x types.Ty) string {
	if l, ok := x.(types.ListTy); ok {
		return "[]" + t.elemType(l.Elem)
	}
	return t.parseType(x)
}

// boxDecls writes the boxes and their conversions.
func (t *TypedGen) boxDecls(b *strings.Builder) {
	for _, name := range t.structs {
		if t.boxed(name) {
			t.boxDecl(b, name)
		}
	}
}

func (t *TypedGen) boxDecl(b *strings.Builder, name string) {
	box, fields := boxName(name), t.Info.Fields[name]
	fmt.Fprintf(b, "// %[1]s is a %[2]s during the parse: the fields that can hold a list are values of the parse, which the\n// conversion of the result converts for the structs that it reaches (TBox in the library).\ntype %[1]s struct {\n\t*%[3]s\n", box, name, t.ref(name))
	var read, zero, fill strings.Builder
	for i, f := range fields {
		if !t.held(f.T) {
			continue
		}
		h := heldField(i)
		fmt.Fprintf(b, "\t%s any // %s\n", h, f.Name)
		fmt.Fprintf(&read, "\tcase %q:\n", f.Name)
		if t.zeroKind(f.T) == "" {
			fmt.Fprintf(&read, "\t\treturn b.%s, true\n", h)
		} else {
			// A list or a struct that is not set reads as the zero value of its type (TZeroField).
			fmt.Fprintf(&read, "\t\treturn b.%[1]s, b.%[1]s != nil\n", h)
		}
		switch t.zeroKind(f.T) {
		case "list":
			fmt.Fprintf(&zero, "\tcase %q:\n\t\treturn c.NewList(nil), true\n", f.Name)
		case "struct":
			of := f.T.(types.NamedTy).Name
			fmt.Fprintf(&zero, "\tcase %q:\n\t\treturn c.MadeOf(&%s{%s: new(%s)}), true\n", f.Name, boxName(of), of, t.ref(of))
		}
		// A field without a value has the zero value of its Go type, or the list that the constructor made.
		fmt.Fprintf(&fill, "\tif b.%[1]s != nil {\n\t\tb.%[2]s.%[3]s = %[4]s\n\t}\n", h, name, t.fieldGo(f.Name), t.dconv(f.T, "b."+h, "a"))
	}
	b.WriteString("\t// public is set once the struct is the public form of the box, which is filled then or later, and once.\n\tpublic bool\n}\n\n")
	fmt.Fprintf(b, "var _ TBox = (*%[1]s)(nil)\n\nfunc (b *%[1]s) TField(name string) (any, bool) {\n\tswitch name {\n%[2]s\t}\n\treturn b.%[3]s.TField(name)\n}\n\n", box, read.String(), name)
	if zero.Len() > 0 {
		fmt.Fprintf(b, "func (b *%s) TZeroField(c *TActCtx, name string) (any, bool) {\n\tswitch name {\n%s\t}\n\treturn b.%s.TZeroField(c, name)\n}\n\n", box, zero.String(), name)
	}
	fmt.Fprintf(b, "func (b *%s) TPublic(s any) any { return %s(s.(*tslabs), b) }\n\n", box, boxConv(name))
	fmt.Fprintf(b, "func (b *%s) TFill(s any) {\n\ta := s.(*tslabs)\n%s}\n\n", box, fill.String())
	fmt.Fprintf(b, "// %[1]s returns the struct of the box v, whose held fields the conversion a fills, or nil for another value.\nfunc %[1]s(a *tslabs, v any) *%[2]s {\n\ta.spend()\n\tb, _ := v.(*%[3]s)\n\tif b == nil {\n\t\treturn nil\n\t}\n\tif !b.public {\n\t\tb.public = true\n\t\ta.Later(b)\n\t}\n\treturn b.%[4]s\n}\n\n", boxConv(name), t.ref(name), box, name)
}

// convertResult returns the body of the function that converts the result v of a typed parse, whose public form
// is result: the conversion fills all that the result reaches before it returns.
func (t *TypedGen) convertResult(result string) string {
	if !t.hasBoxes() {
		return "a.result = true; return " + result
	}
	return "a.result = true; r := " + result + "; a.Finish(a); return r"
}
