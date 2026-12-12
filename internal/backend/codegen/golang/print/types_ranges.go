package print

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/frontend/types"
)

// The range of a list or a tuple that an action reads from a field of a struct is the range it had where it
// was made: an action that builds a struct from it gives the struct the range that covers it. The typed
// library keeps a struct's lists and tuples as Go slices and tuple structs, and those in a field of an open
// type as []any, which have no range, so a struct of a parser that runs the typed library keeps the ranges
// of the lists and tuples of each field that some action reads in an unexported field next to it
// (sxirr_Field), written where the constructor converts the value (tmk_) and read back where the field is
// read (TField). A field holds
//
//   - no range unless it is read and its type may hold a list or a tuple (rangeNone);
//   - the one range of its list or tuple if no element may hold a list or a tuple (rangeOne);
//   - the ranges of its lists and tuples, in the order that a read builds them (rangeAll): a list or tuple
//     before its elements, a nil list or optional value not at all. A field of an open type, whose value
//     is known only at run time, keeps them all (TSeqRanges).
//
// The Go value of a tuple field that a constructor leaves unset is the tuple of the Go zero values of its
// elements, which is no value of the tuple type where an element is a list or a struct, and whose range is
// not the one that the zero value of the type has. A read tuple field of a type with a zero value therefore
// also keeps whether it is set (sxirset_Field), and a read of it while it is unset builds the zero value of
// its type, as node.zero does (TZeroField).

const (
	rangeNone = iota
	rangeOne
	rangeAll
)

// carrierTy reports whether a value of type x may be a list or a tuple, which has a range of its own that a
// Go value does not keep: a list, a tuple, an optional one, or a value of an open type.
func (t *TypedGen) carrierTy(x types.Ty) bool {
	switch x := x.(type) {
	case types.ListTy, types.TupleTy:
		return true
	case types.OptTy:
		return t.carrierTy(x.Elem)
	}
	return t.openTy(x)
}

// openTy reports whether the Go type of x is any (as that of _, or of a join without an interface), whose
// values may be lists and tuples that the Go value holds as []any.
func (t *TypedGen) openTy(x types.Ty) bool { return t.goType(x) == "any" }

// nestsCarrier reports whether a value of type x may hold more than one list or tuple: a list or a tuple
// of type x that holds a value that may be one as an element, an optional one, or a value of an open type.
func (t *TypedGen) nestsCarrier(x types.Ty) bool {
	switch x := x.(type) {
	case types.ListTy:
		return t.carrierTy(x.Elem)
	case types.TupleTy:
		for _, e := range x.Elems {
			if t.carrierTy(e) {
				return true
			}
		}
		return false
	case types.OptTy:
		return t.nestsCarrier(x.Elem)
	}
	return t.openTy(x)
}

// rangeKind returns what the field name of type x keeps of the ranges of its lists and tuples.
func (t *TypedGen) rangeKind(name string, x types.Ty) int {
	switch {
	case !t.direct || !t.reads[name] || !t.carrierTy(x):
		return rangeNone
	case t.nestsCarrier(x):
		return rangeAll
	}
	return rangeOne
}

// keepsSet reports whether the field name of type x keeps whether it is set (sxirset_Field): a read tuple
// field whose type has a zero value.
func (t *TypedGen) keepsSet(name string, x types.Ty) bool {
	_, tuple := x.(types.TupleTy)
	return tuple && t.rangeKind(name, x) != rangeNone && t.G.Prog.Check.HasZero(x)
}

// setField returns the name of the unexported field that keeps whether the field name is set.
func (t *TypedGen) setField(name string) string { return "sxirset_" + t.fieldGo(name) }

// rangeField returns the name of the unexported field that keeps the ranges of the field name.
func (t *TypedGen) rangeField(name string) string { return "sxirr_" + t.fieldGo(name) }

// rangeDecls writes the unexported fields that keep the ranges of the lists and tuples of the fields of the
// struct name.
func (t *TypedGen) rangeDecls(b *strings.Builder, name string) {
	for _, f := range t.Info.Fields[name] {
		switch t.rangeKind(f.Name, f.T) {
		case rangeOne:
			fmt.Fprintf(b, "\t%s %s.Span\n", t.rangeField(f.Name), runtimeAliases["input"])
		case rangeAll:
			fmt.Fprintf(b, "\t%s []%s.Span\n", t.rangeField(f.Name), runtimeAliases["input"])
		}
	}
	// The flags follow the ranges, so that they share the padding at the end of the struct.
	for _, f := range t.Info.Fields[name] {
		if t.keepsSet(f.Name, f.T) {
			fmt.Fprintf(b, "\t%s bool\n", t.setField(f.Name))
		}
	}
}

// rangeMethods writes the methods that let the parser package, which cannot name the unexported fields, set
// and copy the ranges of the struct name.
func (t *TypedGen) rangeMethods(b *strings.Builder, name string) {
	var set, cp, mv strings.Builder
	for i, f := range t.Info.Fields[name] {
		switch t.rangeKind(f.Name, f.T) {
		case rangeOne:
			fmt.Fprintf(&set, "\tcase %d:\n\t\tv.%s = one\n", i, t.rangeField(f.Name))
			fmt.Fprintf(&mv, "\tv.%[1]s = m.Span(from.%[1]s)\n", t.rangeField(f.Name))
		case rangeAll:
			fmt.Fprintf(&set, "\tcase %d:\n\t\tv.%s = all\n", i, t.rangeField(f.Name))
			fmt.Fprintf(&mv, "\tv.%[1]s = m.Spans(from.%[1]s)\n", t.rangeField(f.Name))
		default:
			continue
		}
		fmt.Fprintf(&cp, "\tv.%[1]s = from.%[1]s\n", t.rangeField(f.Name))
		if t.keepsSet(f.Name, f.T) {
			// Ranges are set only for a field that the constructor sets.
			fmt.Fprintf(&set, "\t\tv.%s = true\n", t.setField(f.Name))
			fmt.Fprintf(&cp, "\tv.%[1]s = from.%[1]s\n", t.setField(f.Name))
			fmt.Fprintf(&mv, "\tv.%[1]s = from.%[1]s\n", t.setField(f.Name))
		}
	}
	if set.Len() == 0 {
		return
	}
	fmt.Fprintf(b, "// TSetRanges sets the ranges that the list or tuple of field i had where it was made.\nfunc (v *%[1]s) TSetRanges(i int, one sxirinput.Span, all []sxirinput.Span) {\n\tswitch i {\n%[2]s\t}\n}\n\n", name, set.String())
	fmt.Fprintf(b, "// TCopyRanges copies the ranges of the lists and tuples of from.\nfunc (v *%[1]s) TCopyRanges(from *%[1]s) {\n%[2]s}\n\n", name, cp.String())
	if t.G.directTypedDocument {
		// A typed Document moves the ranges with the struct (typedDocumentMove).
		fmt.Fprintf(b, "// TMoveRanges copies the ranges of the lists and tuples of from, moved by m.\nfunc (v *%[1]s) TMoveRanges(from *%[1]s, m *%[3]s.TMove) {\n%[2]s}\n\n", name, mv.String(), libAlias)
	}
}

// hasRanges reports whether the struct name keeps the ranges of any field.
func (t *TypedGen) hasRanges(name string) bool {
	for _, f := range t.Info.Fields[name] {
		if t.rangeKind(f.Name, f.T) != rangeNone {
			return true
		}
	}
	return false
}

// readField returns the Go expression that reads the field name of type x of the struct v (a Go expression
// of the struct), as a value of the typed library: back, with the ranges that the struct keeps for it if it
// keeps any.
func (t *TypedGen) readField(name string, x types.Ty, v string) string {
	expr := "v." + t.fieldGo(name)
	var cursor string
	switch t.rangeKind(name, x) {
	case rangeOne:
		cursor = fmt.Sprintf("One: v.%s", t.rangeField(name))
	case rangeAll:
		cursor = fmt.Sprintf("All: v.%s", t.rangeField(name))
	default:
		return t.back(x, expr)
	}
	return fmt.Sprintf("func() any { zc := &%s.TRangeCursor{%s}; return %s }()", libAlias, cursor, t.backRanged(x, expr, "zc"))
}

// backRanged is back for a value that may be a list or a tuple whose range, and the range of each list and
// tuple in it, the cursor cur (a Go expression of type *TRangeCursor) hands out, a list or tuple before its
// elements.
func (t *TypedGen) backRanged(x types.Ty, v, cur string) string {
	if !t.carrierTy(x) {
		return t.back(x, v)
	}
	switch x := x.(type) {
	case types.ListTy:
		elem := t.backRanged(x.Elem, "x", cur)
		return fmt.Sprintf("func() any { if %[1]s == nil { return nil }; sp := %[2]s.Next(); kids := make([]any, len(%[1]s)); for i, x := range %[1]s { kids[i] = %[3]s }; return %[4]s.TListAt(kids, sp) }()", v, cur, elem, libAlias)
	case types.TupleTy:
		return t.backRangedHelper(x) + "(" + v + ", " + cur + ")"
	case types.OptTy:
		if optKind(t.goType(x.Elem)) == "tuple" {
			// A pointer to the tuple, nil when absent.
			return fmt.Sprintf("func() any { if %[1]s == nil { return nil }; return %[2]s }()", v, t.backRanged(x.Elem, "(*"+v+")", cur))
		}
		return t.backRanged(x.Elem, v, cur)
	}
	return fmt.Sprintf("%s.TBackRanged(%s, %s, %s)", libAlias, hooksName, v, cur)
}

// rangedHelper writes the helper h of backRanged: the tuple value of a Go tuple.
func (t *TypedGen) rangedHelper(b *strings.Builder, h vhelper) {
	x := h.x.(types.TupleTy)
	fmt.Fprintf(b, "func %s(v %s, zc *%s.TRangeCursor) any {\n", h.name, t.goType(x), libAlias)
	if len(x.Elems) == 0 {
		fmt.Fprintf(b, "\treturn &%s.TSeq{Span: zc.Next(), Typ: %[1]s.TypeTupleValue}\n}\n\n", libAlias)
		return
	}
	// The range is taken before those of the elements.
	fmt.Fprintf(b, "\tsp := zc.Next()\n\treturn &%[1]s.TSeq{Span: sp, Typ: %[1]s.TypeTupleValue, Kids: []any{", libAlias)
	for i, e := range x.Elems {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(t.backRanged(e, fmt.Sprintf("v.E%d", i), "zc"))
	}
	b.WriteString("}}\n}\n\n")
}

// rangeFunc returns the name of the function that appends to rs the ranges of the list or tuple value v of
// type x and of those in it, in the order that backRanged takes them.
func (t *TypedGen) rangeFunc(x types.Ty) string {
	key := t.goType(x)
	if _, opt := x.(types.OptTy); opt {
		// An optional list has the Go type of the list, but a function of its own.
		key = "optional " + key
	}
	if name, ok := t.rfuncs[key]; ok {
		return name
	}
	name := fmt.Sprintf("tr%d", len(t.rfuncs))
	t.rfuncs[key] = name
	t.rfuncList = append(t.rfuncList, listConv{name, x})
	return name
}

// rangeFuncs writes the functions that rangeFunc names, and any that they name.
func (t *TypedGen) rangeFuncs(b *strings.Builder) {
	if t.anyRanges() {
		b.WriteString("// trOne returns the range of the list or tuple value v that an action made, for the struct that is made of it\n// to keep, and the empty range at 0 for a value that holds none.\nfunc trOne(v any) Span {\n\tif n, _ := v.(*TSeq); n != nil {\n\t\treturn n.Span\n\t}\n\treturn Span{}\n}\n\n")
	}
	for i := 0; i < len(t.rfuncList); i++ {
		f := t.rfuncList[i]
		fmt.Fprintf(b, "// %s appends the ranges of the lists and tuples in the value v, a value of type %s.\nfunc %[1]s(v any, rs []Span) []Span {\n", f.name, f.elem)
		switch x := f.elem.(type) {
		case types.ListTy:
			b.WriteString("\tif v == nil {\n\t\treturn rs\n\t}\n\tn, _ := v.(*TSeq)\n\tif n == nil {\n\t\treturn append(rs, sxirinput.Span{})\n\t}\n\trs = append(rs, n.Span)\n")
			if t.carrierTy(x.Elem) {
				fmt.Fprintf(b, "\tfor _, c := range n.Kids {\n\t\trs = %s(c, rs)\n\t}\n", t.rangeFunc(x.Elem))
			}
		case types.TupleTy:
			nested := false
			for _, e := range x.Elems {
				nested = nested || t.carrierTy(e)
			}
			if nested {
				b.WriteString("\tn, _ := v.(*TSeq)\n\tvar sp sxirinput.Span\n\tvar kids []any\n\tif n != nil {\n\t\tsp, kids = n.Span, n.Kids\n\t}\n\trs = append(rs, sp)\n")
			} else {
				b.WriteString("\tn, _ := v.(*TSeq)\n\tvar sp sxirinput.Span\n\tif n != nil {\n\t\tsp = n.Span\n\t}\n\trs = append(rs, sp)\n")
			}
			for i, e := range x.Elems {
				if t.carrierTy(e) {
					fmt.Fprintf(b, "\t{\n\t\tvar c any\n\t\tif %d < len(kids) {\n\t\t\tc = kids[%[1]d]\n\t\t}\n\t\trs = %s(c, rs)\n\t}\n", i, t.rangeFunc(e))
				}
			}
		case types.OptTy:
			// An absent value has no range, as backRanged takes none for it.
			fmt.Fprintf(b, "\tif v == nil {\n\t\treturn rs\n\t}\n\treturn %s(v, rs)\n}\n\n", t.rangeFunc(x.Elem))
			continue
		default:
			// A value of an open type: the ranges of the list and tuple values in it.
			b.WriteString("\treturn TSeqRanges(v, rs)\n}\n\n")
			continue
		}
		b.WriteString("\treturn rs\n}\n\n")
	}
}

// rangeStatements returns the statements of the constructor of the struct name that keep the ranges of its
// fields, whose values the parameters f0, f1, ... hold.
func (t *TypedGen) rangeStatements(name string) string {
	var b strings.Builder
	for i, f := range t.Info.Fields[name] {
		var set string
		switch t.rangeKind(f.Name, f.T) {
		case rangeOne:
			set = fmt.Sprintf("v.TSetRanges(%d, trOne(f%[1]d), nil)", i)
		case rangeAll:
			set = fmt.Sprintf("v.TSetRanges(%d, sxirinput.Span{}, %s(f%[1]d, nil))", i, t.rangeFunc(f.T))
		default:
			continue
		}
		if t.keepsSet(f.Name, f.T) {
			// A tuple value is never nil: the argument of an unset field is.
			fmt.Fprintf(&b, "\tif f%d != nil {\n\t\t%s\n\t}\n", i, set)
			continue
		}
		fmt.Fprintf(&b, "\t%s\n", set)
	}
	return b.String()
}

// anyRanges reports whether any struct keeps the ranges of a field.
func (t *TypedGen) anyRanges() bool {
	for _, name := range t.structs {
		if t.hasRanges(name) {
			return true
		}
	}
	return false
}
