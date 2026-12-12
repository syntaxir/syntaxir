package print

import (
	"fmt"
	"sort"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/types"
)

// Typed views of a generated Go parser with Documents (record 082, Typed Values).
//
// A parser generated with both -types and -document returns the typed result of a Document as a
// view over the Node result of the same Document: Document.ParseValue is Document.Parse followed by
// the view of the root. Each view is a comparable value that holds one Node handle, which already
// resolves the distances of the shifts on its path, so a view reads the positions of the result it
// was taken from without the Document copying any reused value. The views are declared in the parser
// package, beside Parse and Document, since Materialize converts the Node with the converter of the
// parser package (astConv), which the types package cannot import.
//
// The view of a Go type of the typed values:
//
//   - a struct Foo is FooView, with one method per field, named as the Go field, that returns the
//     view of the field's type; an int, string or bool field returns the Go scalar, and an optional
//     one returns the scalar and whether it is present;
//   - a named node type Ident is IdentView, and TNode[string] is TNodeView: Value returns the text;
//     a node of a tuple or a list value is TNodeOfView[V], whose Value is the view V of the value;
//   - a join Expr is ExprView, with one method per member that returns the member's view and
//     whether the value is that member, so no interface value is built;
//   - a list is ListView[V] and a tuple TupleNView[E0, ...], over the views of their elements;
//   - Error is ErrorView, and in a grammar with #missing Missing is MissingView and ErrorValue
//     ErrorValueView;
//   - a value of Go type any, a node of an unknown value and an optional scalar inside a list or a
//     tuple are read as the Node itself.
//
// Every view type has a constructor New<Type>View(Node), which returns the zero view for a Node of
// another type. The views without type parameters have Materialize, which returns the plain typed
// value of the subtree, converted from its Node.

// viewOwnMethods are the methods that every view has; a field or a member method of the same name
// takes "_" suffixes (methodNames). Start, End and Span are already renamed in the plain structs (LibMethodNames).
var viewOwnMethods = map[string]bool{"IsValid": true, "Node": true, "Materialize": true, "Start": true, "End": true, "Span": true}

// viewReservedTypes are the grammar type names whose view would have the name of a view type that
// the parser package declares for the library's types (checkViewNames).
var viewReservedTypes = map[string]string{
	"List":    "the views of lists (ListView)",
	"TNodeOf": "the views of nodes of tuple and list values (TNodeOfView)",
}

// viewNode is the Go type of a Node in the parser package.
const viewNode = "sxirvalue.Node"

// viewGen holds the state of views while it writes the typed views.
type viewGen struct {
	t *TypedGen
	// used holds the view types that a type argument or a value names, which the dispatch of
	// sxirViewOf lists (generic instantiations included); tuples holds the sizes of the tuple views.
	used   map[string]string
	tuples map[int]bool
	// tnodeOf is set when a TNodeOfView is used.
	tnodeOf bool
}

// viewOf returns the Go type of the view of a value of type x and the Go expression of the view of
// the handle h (a Node expression).
func (v *viewGen) viewOf(x types.Ty, h string) (string, string) {
	t := v.t
	note := func(typ, ctor string) (string, string) {
		if _, ok := v.used[typ]; !ok {
			v.used[typ] = ctor
		}
		return typ, ctor + "(" + h + ")"
	}
	switch x := x.(type) {
	case types.BasicTy:
		switch x {
		case types.TyInt, types.TyString, types.TyBool:
			return string(x), "ViewScalar[" + string(x) + "](" + h + ")"
		case types.TyErr:
			if t.missing() {
				return note("ErrorValueView", "NewErrorValueView")
			}
			return note("ErrorView", "NewErrorView")
		}
		return viewNode, h
	case common.Vrule:
		return v.viewOf(t.Vres[x.Name], h)
	case types.TupleTy:
		if len(x.Elems) == 0 {
			t.goType(x)
			return "Unit", "Unit{}"
		}
		v.tuples[len(x.Elems)] = true
		args := make([]string, len(x.Elems))
		for i, e := range x.Elems {
			args[i] = v.elemView(e)
		}
		a := "[" + strings.Join(args, ", ") + "]"
		return note(fmt.Sprintf("Tuple%dView%s", len(x.Elems), a), fmt.Sprintf("NewTuple%dView%s", len(x.Elems), a))
	case types.NodeTy:
		switch {
		case x.Name != "":
			return note(x.Name+"View", "New"+x.Name+"View")
		case x.Value == types.TyTop || x.Value == types.TyAny:
			return viewNode, h
		case x.Value == types.TyString:
			return note("TNodeView", "NewTNodeView")
		}
		switch x.Value.(type) {
		case types.TupleTy, types.ListTy:
			v.tnodeOf = true
			e, _ := v.viewOf(x.Value, h)
			return note("TNodeOfView["+e+"]", "NewTNodeOfView["+e+"]")
		}
		return viewNode, h
	case types.NamedTy:
		if x.Kind == 'c' {
			return note("MissingView", "NewMissingView")
		}
		return note(x.Name+"View", "New"+x.Name+"View")
	case types.ListTy:
		e := v.elemView(x.Elem)
		return note("ListView["+e+"]", "NewListView["+e+"]")
	case types.OptTy:
		if k := optKind(t.goType(x.Elem)); k != "" && k != "tuple" {
			// An optional scalar outside a field has no Go scalar form: it is read as its Node.
			return viewNode, h
		}
		return v.viewOf(x.Elem, h)
	case types.JoinTy:
		if name, ok := t.Joins[x.String()]; ok {
			return note(name+"View", "New"+name+"View")
		}
		if _, ok := t.joinGoType(x); ok {
			return v.viewOf(x.Alts[0], h)
		}
		return viewNode, h
	}
	return viewNode, h
}

// elemView returns the view type of an element of a list or a tuple of type x.
func (v *viewGen) elemView(x types.Ty) string {
	typ, _ := v.viewOf(x, "n")
	return typ
}

// methodNames returns the names of the view methods for the Go names of the fields or the members
// of one type, in order. A name stays as it is unless a method of every view has it
// (viewOwnMethods) or yields[i] is set (the methods of the unnamed members of a join, which yield
// to the members named by their types); such a name takes "_" suffixes until it is neither a method
// of every view nor another name of the list. So a field Node_ keeps the method Node_ beside a field
// Node, whose method is Node__.
func methodNames(names []string, yields []bool) []string {
	yield := func(i int) bool { return viewOwnMethods[names[i]] || yields != nil && yields[i] }
	taken := map[string]bool{}
	for i, n := range names {
		if !yield(i) {
			taken[n] = true
		}
	}
	out := make([]string, len(names))
	for i, n := range names {
		if !yield(i) {
			out[i] = n
			continue
		}
		m := n
		for viewOwnMethods[m] || taken[m] {
			m += "_"
		}
		taken[m] = true
		out[i] = m
	}
	return out
}

// views writes the typed views of the parser to b, and returns the Go type of the view of the
// root type, the expression of the view of the Node n and the names of the view types it declared
// without the "View" suffix (checkViewNames).
func (t *TypedGen) views(b *strings.Builder, root types.Ty) (string, string, []string) {
	v := &viewGen{t: t, used: map[string]string{}, tuples: map[int]bool{}}
	spans := !t.spanless()
	span := func(w *strings.Builder, typ string) {
		if spans {
			fmt.Fprintf(w, "// Start returns the start of the range of the value, in the position unit of the parse.\nfunc (v %[1]s) Start() int { return v.n.Start() }\n\n// End returns the end of the range of the value (exclusive).\nfunc (v %[1]s) End() int { return v.n.End() }\n\n// Span returns the range of the value.\nfunc (v %[1]s) Span() sxirinput.Span { return sxirinput.Span{Start: v.n.Start(), End: v.n.End()} }\n\n", typ)
		}
	}
	errSpan := func(w *strings.Builder, typ string) {
		fmt.Fprintf(w, "// Start returns the start of the range of the value, in the position unit of the parse.\nfunc (v %[1]s) Start() int { return v.n.Start() }\n\n// End returns the end of the range of the value (exclusive).\nfunc (v %[1]s) End() int { return v.n.End() }\n\n// Span returns the range of the value.\nfunc (v %[1]s) Span() sxirinput.Span { return sxirinput.Span{Start: v.n.Start(), End: v.n.End()} }\n\n", typ)
	}
	common := func(w *strings.Builder, typ string) {
		fmt.Fprintf(w, "// IsValid reports whether the view refers to a value. The zero view does not; it stands where the\n// plain typed value is nil.\nfunc (v %[1]s) IsValid() bool { return v.n.IsValid() }\n\n// Node returns the Node that the view reads.\nfunc (v %[1]s) Node() sxirvalue.Node { return v.n }\n\n", typ)
	}
	// materialize writes the Materialize method of the view typ of values of type x.
	materialize := func(w *strings.Builder, typ string, x types.Ty) {
		g := t.goType(x)
		conv := t.conv(x, "ViewSlot(v.n)")
		fmt.Fprintf(w, "// Materialize returns the plain typed value of the view's subtree, converted from its Node. The value\n// shares nothing with the Document.\nfunc (v %[1]s) Materialize() %[2]s {\n\tif !v.n.IsValid() {\n\t\tvar zero %[2]s\n\t\treturn zero\n\t}\n\ta := &astConv{}\n\treturn %[3]s\n}\n\n", typ, g, conv)
	}
	var w strings.Builder
	// Structs.
	for _, name := range t.structs {
		typ := name + "View"
		fmt.Fprintf(&w, "// %[1]s is a read-only view of a value of the struct type %[2]s in a parse result. The zero\n// %[1]s stands where the plain value is nil.\ntype %[1]s struct{ n sxirvalue.Node }\n\n", typ, name)
		fmt.Fprintf(&w, "// New%[1]s returns the view of n as a value of type %[2]s, and the zero view if n is none.\nfunc New%[1]s(n sxirvalue.Node) %[1]s {\n\tif !ViewIs(n, %[2]q) {\n\t\treturn %[1]s{}\n\t}\n\treturn %[1]s{n}\n}\n\n", typ, name)
		common(&w, typ)
		span(&w, typ)
		fields := t.Info.Fields[name]
		goNames := make([]string, len(fields))
		for i, f := range fields {
			goNames[i] = t.fieldGo(f.Name)
		}
		methods := methodNames(goNames, nil)
		for i, f := range fields {
			m := methods[i]
			h := fmt.Sprintf("v.n.Field(%q)", f.Name)
			if o, ok := f.T.(types.OptTy); ok {
				if k := optKind(t.goType(o.Elem)); k != "" && k != "tuple" {
					fmt.Fprintf(&w, "// %[1]s returns the field %[2]s and whether it is present.\nfunc (v %[3]s) %[1]s() (%[4]s, bool) { return ViewOptScalar[%[4]s](%[5]s) }\n\n", m, f.Name, typ, k, h)
					continue
				}
			}
			ft, fe := v.viewOf(f.T, h)
			fmt.Fprintf(&w, "// %[1]s returns the field %[2]s.\nfunc (v %[3]s) %[1]s() %[4]s { return %[5]s }\n\n", m, f.Name, typ, ft, fe)
		}
		materialize(&w, typ, types.NamedTy{Name: name, Kind: 's'})
	}
	// Named node types.
	for _, name := range t.NodeTypes {
		n, _ := t.G.Prog.Check.NodeTypeOf(name)
		under := n.Underlying()
		typ := name + "View"
		fmt.Fprintf(&w, "// %[1]s is a read-only view of a node of the node type %[2]s in a parse result. The zero %[1]s\n// stands where the plain value is nil.\ntype %[1]s struct{ n sxirvalue.Node }\n\n", typ, name)
		fmt.Fprintf(&w, "// New%[1]s returns the view of n as a value of type %[2]s, and the zero view if n is none.\nfunc New%[1]s(n sxirvalue.Node) %[1]s {\n\tif !ViewIs(n, %[2]q) {\n\t\treturn %[1]s{}\n\t}\n\treturn %[1]s{n}\n}\n\n", typ, name)
		common(&w, typ)
		span(&w, typ)
		vt, ve := v.nodeValue(under, "v.n")
		fmt.Fprintf(&w, "// Value returns the value of the node.\nfunc (v %[1]s) Value() %[2]s { return %[3]s }\n\n", typ, vt, ve)
		materialize(&w, typ, types.NodeTy{Name: name, Value: under.Value, Caps: under.Caps})
	}
	// Joins.
	for _, name := range t.aliases {
		v.join(&w, name, span, common, materialize)
	}
	// The views of the library's types.
	fmt.Fprintf(&w, "// TNodeView is a read-only view of a string node in a parse result (TNode[string]).\ntype TNodeView struct{ n sxirvalue.Node }\n\n// NewTNodeView returns the view of n as a string node, and the zero view if n is no string node.\nfunc NewTNodeView(n sxirvalue.Node) TNodeView {\n\tif !ViewIsString(n) {\n\t\treturn TNodeView{}\n\t}\n\treturn TNodeView{n}\n}\n\n")
	common(&w, "TNodeView")
	span(&w, "TNodeView")
	w.WriteString("// Value returns the text of the node.\nfunc (v TNodeView) Value() string { return v.n.Text() }\n\n")
	materialize(&w, "TNodeView", types.NodeTy{Value: types.TyString})
	w.WriteString("// ErrorView is a read-only view of input skipped by error recovery (Error).\ntype ErrorView struct{ n sxirvalue.Node }\n\n// NewErrorView returns the view of n as an error value, and the zero view if n is none.\nfunc NewErrorView(n sxirvalue.Node) ErrorView {\n\tif !ViewIs(n, \"error\") {\n\t\treturn ErrorView{}\n\t}\n\treturn ErrorView{n}\n}\n\n")
	common(&w, "ErrorView")
	errSpan(&w, "ErrorView")
	w.WriteString("// Message returns the message of the error that recovery replaced.\nfunc (v ErrorView) Message() string { return ViewText(v.n, \"message\") }\n\n")
	{
		g := "*Error"
		fmt.Fprintf(&w, "// Materialize returns the plain value of the error.\nfunc (v ErrorView) Materialize() %s {\n\tif !v.n.IsValid() {\n\t\treturn nil\n\t}\n\ta := &astConv{}\n\treturn a.toError(ViewSlot(v.n))\n}\n\n", g)
	}
	if t.missing() {
		w.WriteString("// MissingView is a read-only view of a token that missing-token insertion inserted (Missing).\ntype MissingView struct{ n sxirvalue.Node }\n\n// NewMissingView returns the view of n as a missing value, and the zero view if n is none.\nfunc NewMissingView(n sxirvalue.Node) MissingView {\n\tif !ViewIs(n, \"missing\") {\n\t\treturn MissingView{}\n\t}\n\treturn MissingView{n}\n}\n\n")
		common(&w, "MissingView")
		errSpan(&w, "MissingView")
		w.WriteString("// Expected returns the text of the token that was expected.\nfunc (v MissingView) Expected() string { return ViewText(v.n, \"expected\") }\n\n// Message returns the message of the error.\nfunc (v MissingView) Message() string { return ViewText(v.n, \"message\") }\n\n")
		w.WriteString("// Materialize returns the plain value of the missing token.\nfunc (v MissingView) Materialize() *Missing {\n\tif !v.n.IsValid() {\n\t\treturn nil\n\t}\n\ta := &astConv{}\n\treturn a.toMissing(ViewSlot(v.n))\n}\n\n")
		w.WriteString("// ErrorValueView is a read-only view of a value of type error: an Error or a Missing (ErrorValue).\ntype ErrorValueView struct{ n sxirvalue.Node }\n\n// NewErrorValueView returns the view of n as a value of type error, and the zero view if n is none.\nfunc NewErrorValueView(n sxirvalue.Node) ErrorValueView {\n\tif !ViewIs(n, \"error\") && !ViewIs(n, \"missing\") {\n\t\treturn ErrorValueView{}\n\t}\n\treturn ErrorValueView{n}\n}\n\n")
		common(&w, "ErrorValueView")
		errSpan(&w, "ErrorValueView")
		w.WriteString("// Error returns the view of the value as an Error, and whether it is one.\nfunc (v ErrorValueView) Error() (ErrorView, bool) { e := NewErrorView(v.n); return e, e.IsValid() }\n\n// Missing returns the view of the value as a Missing, and whether it is one.\nfunc (v ErrorValueView) Missing() (MissingView, bool) { m := NewMissingView(v.n); return m, m.IsValid() }\n\n")
		w.WriteString("// Materialize returns the plain value.\nfunc (v ErrorValueView) Materialize() ErrorValue {\n\tif !v.n.IsValid() {\n\t\treturn nil\n\t}\n\ta := &astConv{}\n\treturn a.toErrorValue(ViewSlot(v.n))\n}\n\n")
		v.used["MissingView"], v.used["ErrorValueView"] = "NewMissingView", "NewErrorValueView"
	}
	v.used["TNodeView"], v.used["ErrorView"] = "NewTNodeView", "NewErrorView"
	rootType, rootExpr := v.viewOf(root, "n")
	// The generic views. Their methods read an element with sxirViewOf, which dispatches on the type
	// argument without allocating.
	w.WriteString(`// ListView is a read-only view of a list in a parse result: the elements as views V, which are Go
// scalars for lists of int, string or bool and Nodes for lists of values without a Go type of their
// own. The zero ListView stands where the plain list is nil.
type ListView[V any] struct{ n sxirvalue.Node }

// NewListView returns the view of the list n, and the zero view if n is no list.
func NewListView[V any](n sxirvalue.Node) ListView[V] {
	if !n.IsValid() {
		return ListView[V]{}
	}
	if k := n.Kind(); k != sxirvalue.KindList && k != sxirvalue.KindListValue {
		return ListView[V]{}
	}
	return ListView[V]{n}
}

// IsValid reports whether the view refers to a list. The zero view does not; it stands where the
// plain list is nil.
func (l ListView[V]) IsValid() bool { return l.n.IsValid() }

// Node returns the Node of the list, whose elements hold the ranges of the elements.
func (l ListView[V]) Node() sxirvalue.Node { return l.n }

// Len returns the number of elements.
func (l ListView[V]) Len() int {
	if !l.n.IsValid() {
		return 0
	}
	return l.n.Len()
}

// At returns the element i. It panics if i is out of the range [0, Len()).
func (l ListView[V]) At(i int) V { return sxirViewOf[V](l.n.Elem(i)) }

// All returns the elements in order.
func (l ListView[V]) All() iter.Seq2[int, V] {
	return func(yield func(int, V) bool) {
		if !l.n.IsValid() {
			return
		}
		for i, e := range l.n.Elems() {
			if !yield(i, sxirViewOf[V](e)) {
				return
			}
		}
	}
}

`)
	v.used["ListView"] = ""
	if v.tnodeOf {
		w.WriteString("// TNodeOfView is a read-only view of a node of a tuple or a list value, whose Value is the view V of\n// that value.\ntype TNodeOfView[V any] struct{ n sxirvalue.Node }\n\n// NewTNodeOfView returns the view of n as a node of a tuple or a list value, and the zero view if n\n// is none.\nfunc NewTNodeOfView[V any](n sxirvalue.Node) TNodeOfView[V] {\n\tif !n.IsValid() {\n\t\treturn TNodeOfView[V]{}\n\t}\n\tif k := n.Kind(); k != sxirvalue.KindTuple && k != sxirvalue.KindList {\n\t\treturn TNodeOfView[V]{}\n\t}\n\treturn TNodeOfView[V]{n}\n}\n\n")
		common(&w, "TNodeOfView[V]")
		span(&w, "TNodeOfView[V]")
		w.WriteString("// Value returns the view of the value of the node.\nfunc (v TNodeOfView[V]) Value() V { return sxirViewOf[V](v.n) }\n\n")
	}
	var sizes []int
	for n := range v.tuples {
		sizes = append(sizes, n)
	}
	sort.Ints(sizes)
	for _, n := range sizes {
		params := make([]string, n)
		for i := range params {
			params[i] = fmt.Sprintf("E%d", i)
		}
		typ := fmt.Sprintf("Tuple%dView[%s]", n, strings.Join(params, ", "))
		fmt.Fprintf(&w, "// Tuple%[1]dView is a read-only view of a tuple of %[1]d elements, whose methods E0, ... return the views\n// of the elements.\ntype Tuple%[1]dView[%[2]s any] struct{ n sxirvalue.Node }\n\n// NewTuple%[1]dView returns the view of the tuple n, and the zero view if n is no tuple.\nfunc NewTuple%[1]dView[%[2]s any](n sxirvalue.Node) %[3]s {\n\tif !n.IsValid() {\n\t\treturn %[3]s{}\n\t}\n\tif k := n.Kind(); k != sxirvalue.KindTuple && k != sxirvalue.KindTupleValue {\n\t\treturn %[3]s{}\n\t}\n\treturn %[3]s{n}\n}\n\n", n, strings.Join(params, ", "), typ)
		common(&w, typ)
		for i := range params {
			fmt.Fprintf(&w, "// E%[1]d returns the view of the element %[1]d.\nfunc (v %[2]s) E%[1]d() E%[1]d { return sxirViewOf[E%[1]d](ViewKid(v.n, %[1]d)) }\n\n", i, typ)
		}
	}
	// The dispatch of the element views: a type switch on a pointer to the result, which keeps the
	// result on the stack.
	var cases []string
	for typ, ctor := range v.used {
		if ctor != "" {
			cases = append(cases, typ)
		}
	}
	sort.Strings(cases)
	w.WriteString("// sxirViewOf returns the view of type V of the value n, for the elements of the generic views.\nfunc sxirViewOf[V any](n sxirvalue.Node) (out V) {\n\tswitch p := any(&out).(type) {\n\tcase *sxirvalue.Node:\n\t\t*p = n\n\tcase *int:\n\t\t*p = ViewScalar[int](n)\n\tcase *string:\n\t\t*p = ViewScalar[string](n)\n\tcase *bool:\n\t\t*p = ViewScalar[bool](n)\n")
	for _, typ := range cases {
		fmt.Fprintf(&w, "\tcase *%s:\n\t\t*p = %s(n)\n", typ, v.used[typ])
	}
	w.WriteString("\t}\n\treturn out\n}\n\n")
	b.WriteString(w.String())
	declared := append(append(append([]string{}, t.structs...), t.NodeTypes...), t.aliases...)
	declared = append(declared, "TNode", "Error", "List")
	if t.missing() {
		declared = append(declared, "Missing", "ErrorValue")
	}
	if v.tnodeOf {
		declared = append(declared, "TNodeOf")
	}
	for _, n := range sizes {
		declared = append(declared, fmt.Sprintf("Tuple%d", n))
	}
	return rootType, rootExpr, declared
}

// nodeValue returns the view type of the Value of a node of the unnamed node type under, read from
// the node h itself, and its expression.
func (v *viewGen) nodeValue(under types.NodeTy, h string) (string, string) {
	switch x := under.Value.(type) {
	case types.BasicTy:
		if x == types.TyString {
			return "string", h + ".Text()"
		}
		return viewNode, h
	case types.TupleTy, types.ListTy:
		return v.viewOf(x, h)
	}
	return viewNode, h
}

// joinMember is a member of a join view: the name of its method and the type and expression of its
// view.
type joinMember struct {
	method, typ, expr string
	// types are the node types that select the member; open marks the member that every other node
	// selects (node[_]); unnamed marks an unnamed node member, whose method yields its name to a
	// member named by its type (methodNames).
	types   []string
	open    bool
	unnamed bool
}

// join writes the view of the join name: a member method per member, which reports whether the value
// is that member, as the converter of the join (converters) decides it.
func (v *viewGen) join(w *strings.Builder, name string, span, own func(*strings.Builder, string), materialize func(*strings.Builder, string, types.Ty)) {
	t := v.t
	u := t.joinOf(name)
	typ := name + "View"
	var members []joinMember
	add := func(m joinMember) { members = append(members, m) }
	errType, errExpr := "ErrorView", "ErrorView{v.n}"
	add(joinMember{method: "Error", typ: errType, expr: errExpr, types: []string{"error"}})
	if t.missing() {
		add(joinMember{method: "Missing", typ: "MissingView", expr: "MissingView{v.n}", types: []string{"missing"}})
	}
	named := map[string]bool{}
	for _, m := range u.Alts {
		switch m := m.(type) {
		case types.NodeTy:
			if m.Name != "" {
				named[m.Name] = true
				add(joinMember{method: m.Name, typ: m.Name + "View", expr: m.Name + "View{v.n}", types: []string{m.Name}})
			}
		case types.NamedTy:
			if m.Kind != 'c' {
				named[m.Name] = true
				add(joinMember{method: m.Name, typ: m.Name + "View", expr: m.Name + "View{v.n}", types: []string{m.Name}})
			}
		}
	}
	// The unnamed node members, each selected by the kinds of node it takes and by the named node
	// types of those kinds that are no members (joinKindCases).
	kinds, open := common.JoinNodeMembers(u)
	unnamed := map[string]*joinMember{}
	var order []string
	for _, m := range u.Alts {
		n, ok := m.(types.NodeTy)
		if !ok || n.Name != "" {
			continue
		}
		key := n.String()
		if _, ok := unnamed[key]; ok {
			continue
		}
		mt, me := v.viewOf(n, "v.n")
		method := "OtherNode"
		switch {
		case n.Value == types.TyTop || n.Value == types.TyAny:
			method = "AnyNode"
		case n.Value == types.TyString:
			method = "TNode"
		default:
			switch n.Value.(type) {
			case types.TupleTy:
				method = "TupleNode"
			case types.ListTy:
				method = "ListNode"
			}
		}
		jm := &joinMember{method: method, typ: mt, expr: me, open: open, unnamed: true}
		unnamed[key] = jm
		order = append(order, key)
	}
	if !open {
		for _, k := range kinds {
			jm := unnamed[k.Member.String()]
			jm.types = append(jm.types, k.Kind)
			for _, nt := range t.NodeTypes {
				if named[nt] {
					continue
				}
				n, _ := t.G.Prog.Check.NodeTypeOf(nt)
				if kk, ok := common.NamedNodeKind(n.Underlying()); ok && kk == k.Kind {
					jm.types = append(jm.types, nt)
				}
			}
		}
	}
	for _, key := range order {
		add(*unnamed[key])
	}
	names := make([]string, len(members))
	yields := make([]bool, len(members))
	for i, m := range members {
		names[i], yields[i] = m.method, m.unnamed
	}
	for i, m := range methodNames(names, yields) {
		members[i].method = m
	}
	fmt.Fprintf(w, "// %[1]s is a read-only view of a value of the join type %[2]s in a parse result: a method per\n// member reports whether the value is that member and returns its view. The zero %[1]s stands where\n// the plain value is nil.\ntype %[1]s struct{ n sxirvalue.Node }\n\n", typ, name)
	fmt.Fprintf(w, "// New%[1]s returns the view of n as a value of type %[2]s, and the zero view if n is none.\nfunc New%[1]s(n sxirvalue.Node) %[1]s {\n\tif (%[1]s{n}).sxirMember() == 0 {\n\t\treturn %[1]s{}\n\t}\n\treturn %[1]s{n}\n}\n\n", typ, name)
	// sxirMember numbers the member of the value from 1, and 0 for none.
	fmt.Fprintf(w, "// sxirMember returns the number of the member that the value is, from 1, and 0 if it is none.\nfunc (v %s) sxirMember() int {\n\tif !v.n.IsValid() || v.n.Kind() == sxirvalue.KindValue {\n\t\treturn 0\n\t}\n\tswitch v.n.Type() {\n", typ)
	openIndex := 0
	for i, m := range members {
		if m.open {
			openIndex = i + 1
		}
		if len(m.types) == 0 {
			continue
		}
		quoted := make([]string, len(m.types))
		for j, s := range m.types {
			quoted[j] = fmt.Sprintf("%q", s)
		}
		fmt.Fprintf(w, "\tcase %s:\n\t\treturn %d\n", strings.Join(quoted, ", "), i+1)
	}
	fmt.Fprintf(w, "\t}\n\treturn %d\n}\n\n", openIndex)
	own(w, typ)
	span(w, typ)
	for i, m := range members {
		fmt.Fprintf(w, "// %[1]s returns the view of the value as a member of type %[2]s, and whether it is one.\nfunc (v %[3]s) %[1]s() (%[2]s, bool) {\n\tif v.sxirMember() != %[4]d {\n\t\treturn %[2]s{}, false\n\t}\n\treturn %[5]s, true\n}\n\n", m.method, m.typ, typ, i+1, m.expr)
	}
	materialize(w, typ, u)
}

// checkViewNames rejects a type of the grammar whose view would have the name of a view type that
// the parser package declares for the library's types (viewReservedTypes), and a type NewX whose
// view NewXView would have the name of the constructor of a view XView that the package declares:
// declared lists the view types that views wrote, by their names without the "View" suffix.
func (t *TypedGen) checkViewNames(declared []string) error {
	var names []string
	for name := range t.G.Prog.Types {
		if _, ok := viewReservedTypes[name]; ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) > 0 {
		return fmt.Errorf("the type %s has a view named %sView, which is the name of the view type that a parser with Documents declares for %s; rename the type", names[0], names[0], viewReservedTypes[names[0]])
	}
	views := map[string]bool{}
	for _, x := range declared {
		views[x] = true
	}
	for name := range t.G.Prog.Types {
		if x, ok := strings.CutPrefix(name, "New"); ok && views[x] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) > 0 {
		x := strings.TrimPrefix(names[0], "New")
		if _, ok := t.G.Prog.Types[x]; ok {
			return fmt.Errorf("the type %s has a view named %sView, which is the name of the constructor of the view of the type %s in a parser with Documents; rename one of the types", names[0], names[0], x)
		}
		return fmt.Errorf("the type %s has a view named %sView, which is the name of the constructor of the library's view %sView in a parser with Documents; rename the type", names[0], names[0], x)
	}
	return nil
}
