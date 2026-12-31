package print

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/frontend/types"
)

// The range of a list or a tuple that an action reads from a field of a struct is the range it had where it
// was made: an action that builds a struct from it gives the struct the range that covers it. The typed
// library keeps a struct's lists and tuples as Go slices and tuple structs, which have no range, so a struct
// of a parser that runs the typed library keeps the ranges of the lists and tuples of each field that some
// action reads in an unexported field next to it (sxirr_Field), written where the constructor converts the
// value (tmk_) and read back where the field is read (TField). A field holds
//
//   - no range unless it is read and its type is a list or a tuple (rangeNone);
//   - the one range of its list or tuple if no element is a list or a tuple (rangeOne);
//   - the ranges of its list or tuple and of those inside it, in the order that a read builds them
//     (rangeAll): a list or tuple before its elements, a nil list not at all.

const (
	rangeNone = iota
	rangeOne
	rangeAll
)

// carrierTy reports whether a value of type x is a list or a tuple, which has a range of its own that a Go
// value does not keep.
func carrierTy(x types.Ty) bool {
	switch x.(type) {
	case types.ListTy, types.TupleTy:
		return true
	}
	return false
}

// nestsCarrier reports whether a list or a tuple of type x holds another list or tuple, or a value that
// holds one, as an element.
func nestsCarrier(x types.Ty) bool {
	switch x := x.(type) {
	case types.ListTy:
		return carrierTy(x.Elem) || nestsCarrier(x.Elem)
	case types.TupleTy:
		for _, e := range x.Elems {
			if carrierTy(e) || nestsCarrier(e) {
				return true
			}
		}
	}
	return false
}

// rangeKind returns what the field name of type x keeps of the ranges of its lists and tuples.
func (t *TypedGen) rangeKind(name string, x types.Ty) int {
	switch {
	case !t.direct || !t.reads[name] || !carrierTy(x):
		return rangeNone
	case nestsCarrier(x):
		return rangeAll
	}
	return rangeOne
}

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
}

// rangeMethods writes the methods that let the parser package, which cannot name the unexported fields, set
// and copy the ranges of the struct name.
func (t *TypedGen) rangeMethods(b *strings.Builder, name string) {
	var set, cp strings.Builder
	for i, f := range t.Info.Fields[name] {
		switch t.rangeKind(f.Name, f.T) {
		case rangeOne:
			fmt.Fprintf(&set, "\tcase %d:\n\t\tv.%s = one\n", i, t.rangeField(f.Name))
		case rangeAll:
			fmt.Fprintf(&set, "\tcase %d:\n\t\tv.%s = all\n", i, t.rangeField(f.Name))
		default:
			continue
		}
		fmt.Fprintf(&cp, "\tv.%[1]s = from.%[1]s\n", t.rangeField(f.Name))
	}
	if set.Len() == 0 {
		return
	}
	fmt.Fprintf(b, "// TSetRanges sets the ranges that the list or tuple of field i had where it was made.\nfunc (v *%[1]s) TSetRanges(i int, one sxirinput.Span, all []sxirinput.Span) {\n\tswitch i {\n%[2]s\t}\n}\n\n", name, set.String())
	fmt.Fprintf(b, "// TCopyRanges copies the ranges of the lists and tuples of from.\nfunc (v *%[1]s) TCopyRanges(from *%[1]s) {\n%[2]s}\n\n", name, cp.String())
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
	return fmt.Sprintf("func() any { zc := &sxirRangeCursor{%s}; return %s }()", cursor, t.backRanged(x, expr, "zc"))
}

// backRanged is back for a list or a tuple whose range, and the range of each list and
// tuple in it, the cursor cur (a Go expression of type *sxirRangeCursor) hands out, a list or tuple before its
// elements.
func (t *TypedGen) backRanged(x types.Ty, v, cur string) string {
	switch x := x.(type) {
	case types.ListTy:
		elem := t.backRanged(x.Elem, "x", cur)
		return fmt.Sprintf("func() any { if %[1]s == nil { return nil }; sp := %[2]s.Next(); kids := make([]any, len(%[1]s)); for i, x := range %[1]s { kids[i] = %[3]s }; return sxirListAt(kids, sp) }()", v, cur, elem)
	case types.TupleTy:
		return t.backRangedHelper(x) + "(" + v + ", " + cur + ")"
	}
	return t.back(x, v)
}

// rangedHelper writes the helper h of backRanged: the tuple value of a Go tuple.
func (t *TypedGen) rangedHelper(b *strings.Builder, h vhelper) {
	x := h.x.(types.TupleTy)
	fmt.Fprintf(b, "func %s(v %s, zc *sxirRangeCursor) any {\n", h.name, t.goType(x))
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
	if name, ok := t.rfuncs[key]; ok {
		return name
	}
	name := fmt.Sprintf("%s%d", rangesFuncs, len(t.rfuncs))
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
			if carrierTy(x.Elem) {
				fmt.Fprintf(b, "\tfor _, c := range n.Kids {\n\t\trs = %s(c, rs)\n\t}\n", t.rangeFunc(x.Elem))
			}
		case types.TupleTy:
			nested := false
			for _, e := range x.Elems {
				nested = nested || carrierTy(e)
			}
			if nested {
				b.WriteString("\tn, _ := v.(*TSeq)\n\tvar sp sxirinput.Span\n\tvar kids []any\n\tif n != nil {\n\t\tsp, kids = n.Span, n.Kids\n\t}\n\trs = append(rs, sp)\n")
			} else {
				b.WriteString("\tn, _ := v.(*TSeq)\n\tvar sp sxirinput.Span\n\tif n != nil {\n\t\tsp = n.Span\n\t}\n\trs = append(rs, sp)\n")
			}
			for i, e := range x.Elems {
				if carrierTy(e) {
					fmt.Fprintf(b, "\t{\n\t\tvar c any\n\t\tif %d < len(kids) {\n\t\t\tc = kids[%[1]d]\n\t\t}\n\t\trs = %s(c, rs)\n\t}\n", i, t.rangeFunc(e))
				}
			}
		}
		b.WriteString("\treturn rs\n}\n\n")
	}
}

// rangeStatements returns the statements of the constructor of the struct name that keep the ranges of its
// fields, whose values the parameters f0, f1, ... hold.
func (t *TypedGen) rangeStatements(name string) string {
	var b strings.Builder
	for i, f := range t.Info.Fields[name] {
		switch t.rangeKind(f.Name, f.T) {
		case rangeOne:
			fmt.Fprintf(&b, "\tv.TSetRanges(%d, trOne(f%[1]d), nil)\n", i)
		case rangeAll:
			fmt.Fprintf(&b, "\t{\n\t\trs := %s.TExact(%s(f%d, nil))\n\t\ta.extra += uint64(cap(rs)) * uint64(unsafe.Sizeof(sxirinput.Span{}))\n\t\tv.TSetRanges(%[3]d, sxirinput.Span{}, rs)\n\t}\n", libAlias, t.rangeFunc(f.T), i)
		}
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

// rangeHelpers writes, into the types package, what a read of a field that keeps ranges uses: the cursor
// that hands out the ranges in the order that the read builds the lists and tuples, and the makers of a list
// value with a range.
func (t *TypedGen) rangeHelpers(b *strings.Builder) {
	if !t.anyRanges() {
		return
	}
	b.WriteString(`// sxirRangeCursor hands out the ranges that the lists and tuples of a field had where they were made, in the
// order that a read of the field builds them: a list or a tuple before its elements, the elements in order, and
// only those that are not nil. A field whose lists and tuples hold no list or tuple stores the one range in
// One; a field of nested lists and tuples stores them all in All.
type sxirRangeCursor struct {
	One sxirinput.Span
	All []sxirinput.Span
	I   int
}

// Next returns the next range; a cursor that has none left hands out the empty range at 0.
func (c *sxirRangeCursor) Next() sxirinput.Span {
	if c.All == nil {
		return c.One
	}
	if c.I >= len(c.All) {
		return sxirinput.Span{}
	}
	r := c.All[c.I]
	c.I++
	return r
}

// sxirListAt returns the list value of kids with the range r that the list had where it was made.
func sxirListAt(kids []any, r sxirinput.Span) any {
	return &rt.TSeq{Typ: rt.TypeListValue, Kids: kids, Span: r}
}

`)
}

// astRangeStatements returns the statements of the converter of the struct name (the struct v, converted
// from the node n) that keep the ranges of its fields as rangeStatements does for the typed library: the
// range of the list or tuple node of a field, and of those in it. A converted struct is then equal to the
// one that the typed library makes, its unexported fields included. span names the type of a range.
func (t *TypedGen) astRangeStatements(name, span string) string {
	var b strings.Builder
	for i, f := range t.Info.Fields[name] {
		switch t.rangeKind(f.Name, f.T) {
		case rangeOne:
			fmt.Fprintf(&b, "\tv.TSetRanges(%d, astRangeOne(a.field(n, %q)), nil)\n", i, f.Name)
		case rangeAll:
			fmt.Fprintf(&b, "\t{\n\t\trs := %s.TExact(%s(a.field(n, %q), nil))\n\t\ta.extra += uint64(cap(rs)) * uint64(unsafe.Sizeof(%s{}))\n\t\tv.TSetRanges(%d, %[4]s{}, rs)\n\t}\n", libAlias, t.astRangeFunc(f.T), f.Name, span, i)
		}
	}
	return b.String()
}

// astRangeFunc returns the name of the function that appends to rs the ranges of the list or tuple node v
// of type x and of those in it, in the order of rangeFunc.
func (t *TypedGen) astRangeFunc(x types.Ty) string {
	key := t.goType(x)
	if name, ok := t.arfuncs[key]; ok {
		return name
	}
	name := fmt.Sprintf("astRanges%d", len(t.arfuncs))
	t.arfuncs[key] = name
	t.arfuncList = append(t.arfuncList, listConv{name, x})
	return name
}

// astRangeFuncs writes astRangeOne and the functions that astRangeFunc names, and any that they name, as
// rangeFuncs writes those of the typed library: a nil list holds no range, another value that is not a
// node the empty range at 0. span names the type of a range.
func (t *TypedGen) astRangeFuncs(b *strings.Builder, span string) {
	if !t.anyRanges() {
		return
	}
	fmt.Fprintf(b, "// astRangeOne returns the range of the list or tuple node v, and the empty range at 0 for a value\n// that is no node, as trOne does for a typed value.\nfunc astRangeOne(v any) %[1]s {\n\tif n, _ := v.(*StoredNode); n != nil {\n\t\treturn %[1]s{Start: int32(n.Start()), End: int32(n.End())}\n\t}\n\treturn %[1]s{}\n}\n\n", span)
	// astRangeKid is an element of a list or tuple node as a value: nil for an absent element.
	b.WriteString("// astRangeKid returns the element c of a list or tuple node as a value, and nil for none.\nfunc astRangeKid(c *StoredNode) any {\n\tif c == nil {\n\t\treturn nil\n\t}\n\treturn c\n}\n\n")
	for i := 0; i < len(t.arfuncList); i++ {
		f := t.arfuncList[i]
		fmt.Fprintf(b, "// %s appends the ranges of the list or tuple node v and of those in it, a value of type %s.\nfunc %[1]s(v any, rs []%[3]s) []%[3]s {\n", f.name, f.elem, span)
		switch x := f.elem.(type) {
		case types.ListTy:
			fmt.Fprintf(b, "\tif v == nil {\n\t\treturn rs\n\t}\n\tn, _ := v.(*StoredNode)\n\tif n == nil {\n\t\treturn append(rs, %[1]s{})\n\t}\n\trs = append(rs, %[1]s{Start: int32(n.Start()), End: int32(n.End())})\n", span)
			if carrierTy(x.Elem) {
				fmt.Fprintf(b, "\tfor _, c := range NodeElems(n) {\n\t\trs = %s(astRangeKid(c), rs)\n\t}\n", t.astRangeFunc(x.Elem))
			}
		case types.TupleTy:
			fmt.Fprintf(b, "\tn, _ := v.(*StoredNode)\n\tvar sp %[1]s\n\tif n != nil {\n\t\tsp = %[1]s{Start: int32(n.Start()), End: int32(n.End())}\n\t}\n\trs = append(rs, sp)\n", span)
			nested := false
			for _, e := range x.Elems {
				nested = nested || carrierTy(e)
			}
			if nested {
				b.WriteString("\tvar kids []any\n\tif n != nil {\n\t\tfor _, c := range NodeElems(n) {\n\t\t\tkids = append(kids, astRangeKid(c))\n\t\t}\n\t}\n")
			}
			for i, e := range x.Elems {
				if carrierTy(e) {
					fmt.Fprintf(b, "\t{\n\t\tvar c any\n\t\tif %d < len(kids) {\n\t\t\tc = kids[%[1]d]\n\t\t}\n\t\trs = %s(c, rs)\n\t}\n", i, t.astRangeFunc(e))
				}
			}
		}
		b.WriteString("\treturn rs\n}\n\n")
	}
}
