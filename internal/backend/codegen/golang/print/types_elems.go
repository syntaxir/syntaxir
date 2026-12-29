package print

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/ir/code/action"
)

// elemsNew returns the call of the constructor of the final struct t whose fields of a bit of t.Elems are given
// as the elements of a list (go-list-fields), with the arguments a. A field that is a list and keeps no range
// converts the elements (elemsField), in the constructor tmk_eM_T of the mask M of such fields, which elemCtors
// records for typedLib; any other field takes the list value of its elements, made as hull makes it but charging
// nothing, since the lowering charged the units where the elements were made.
func (t *TypedGen) elemsNew(n action.New, a []string) string {
	fields := t.Info.Fields[n.Type]
	var direct uint64
	args := make([]string, len(a))
	for i, x := range a {
		args[i] = x
		if n.Elems&(1<<i) == 0 {
			continue
		}
		if t.elemsField(fields[i].Name, fields[i].T) {
			direct |= 1 << i
			continue
		}
		args[i] = "any(c.P.ActionHull(c, false, " + x + "))"
	}
	if direct == 0 {
		return "tmk_" + n.Type + "(" + strings.Join(append([]string{"c", "true"}, args...), ", ") + ")"
	}
	if t.elemCtors[n.Type] == nil {
		t.elemCtors[n.Type] = map[uint64]bool{}
	}
	if t.elemsDeclared && !t.elemCtors[n.Type][direct] {
		t.elemCtorDecl(&t.lateCtors, n.Type, direct)
	}
	t.elemCtors[n.Type][direct] = true
	return elemCtorName(n.Type, direct) + "(" + strings.Join(append([]string{"c"}, args...), ", ") + ")"
}

// elemCtorName returns the name of the constructor of the struct type name that takes the elements of the lists
// of the fields of the mask. The mask stands before the type, as in staticCtor.name.
func elemCtorName(name string, mask uint64) string { return fmt.Sprintf("tmk_e%x_%s", mask, name) }

// elemsField reports whether the field name of type x converts from the elements of a list: it is a list,
// whose converter (tlistOrder) takes the elements, and the struct keeps no range of it.
func (t *TypedGen) elemsField(name string, x types.Ty) bool {
	_, ok := x.(types.ListTy)
	return ok && t.rangeKind(name, x) == rangeNone
}

// elemsConv returns the Go expression that converts the elements kids to the list type x, with the chunks a: the
// converter of x from elements, which typedLib writes beside the converter from a list value.
func (t *TypedGen) elemsConv(x types.ListTy, kids, a string) string {
	conv := t.dconv(x, "nil", a)
	name := conv[:strings.IndexByte(conv, '(')]
	if t.listsDeclared && !t.elemLists[name] {
		panic("internal error: a typed table printed after the typed values calls " + name + "e, which they do not declare")
	}
	t.elemLists[name] = true
	return name + "e(" + a + ", " + kids + ")"
}

// elemCtorsDecls writes the constructors of the final structs whose fields of a mask are given as the elements of
// lists (elemsNew), which the tables printed so far call. A table printed later (traced) declares the others that it
// calls in lateCtors: its rules are lowered as those of the table that it copies, unless a bisection limit falls
// between the two.
func (t *TypedGen) elemCtorsDecls(b *strings.Builder) {
	t.elemsDeclared = true
	for _, name := range t.structs {
		for _, mask := range slices.Sorted(maps.Keys(t.elemCtors[name])) {
			t.elemCtorDecl(b, name, mask)
		}
	}
}

// elemCtorDecl writes the constructor of the struct name whose fields of mask are given as the elements of lists: it
// converts those fields from the elements and the others as tmk_T does. A field converted from elements takes the
// conversion steps (spend) that the converter from its list value took: one for the list, then one for each element.
func (t *TypedGen) elemCtorDecl(b *strings.Builder, name string, mask uint64) {
	fields := t.Info.Fields[name]
	params := []string{"c *TActCtx"}
	for i := range fields {
		if mask&(1<<i) != 0 {
			params = append(params, fmt.Sprintf("f%d []any", i))
		} else {
			params = append(params, fmt.Sprintf("f%d any", i))
		}
	}
	fmt.Fprintf(b, "// %[4]s makes the %[1]s that is the result of a rule, of whose fields of the mask %#[2]x it\n// is given the elements of the lists.\nfunc %[4]s(%[3]s) any {\n\ta := c.P.Ext.(*tslabs)\n\tv := astNew(&a.t%[1]s)\n", name, mask, strings.Join(params, ", "), elemCtorName(name, mask))
	for i, f := range fields {
		conv := t.dconv(f.T, fmt.Sprintf("f%d", i), "a")
		if mask&(1<<i) != 0 {
			// The step that the converter from a list value takes for the list before those of its
			// elements, so that the conversion takes the steps it took from the list value.
			b.WriteString("\ta.spend()\n")
			conv = t.elemsConv(f.T.(types.ListTy), fmt.Sprintf("f%d", i), "a")
		}
		fmt.Fprintf(b, "\tv.%s = %s\n", t.fieldGo(f.Name), conv)
	}
	b.WriteString(t.rangeStatements(name))
	if !t.spanless() {
		b.WriteString("\ts, e := c.Range()\n\tv.Span = Span{Start: int32(s), End: int32(e)}\n")
	}
	b.WriteString("\treturn v\n}\n\n")
}
