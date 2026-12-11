// Package valuetest reads the elements of stored lists in tests that place no element at a
// distance (record 082): a read at a distance other than 0 is a failure of the test's premise.
package valuetest

import (
	"fmt"
	"iter"
	"reflect"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// At returns the element x that its list places at the distance d, for a test whose values are
// never shifted: d must be 0 and x must not be a shift object.
func At(x *valueimpl.Node, d int32) *valueimpl.Node {
	if d != 0 {
		panic(fmt.Sprintf("valuetest: an element at the distance %d", d))
	}
	if x.IsShift() {
		panic("valuetest: an element that is a shift object")
	}
	return x
}

// Elems returns the elements of d in order, as At reads them.
func Elems(d *valueimpl.Data[valueimpl.Node]) iter.Seq2[int, *valueimpl.Node] {
	return func(yield func(int, *valueimpl.Node) bool) {
		for i, r := range d.All() {
			if !yield(i, At(r.Node, r.Dist)) {
				return
			}
		}
	}
}

// Field returns the value stored in the field name of x, or nil when x has no such field.
func Field(x *valueimpl.Node, name string) any {
	v, _ := x.D().FieldValue(name)
	return v
}

// Equal reports whether a and b denote the same value in the same representation: the same shift
// distance and shift objects, and stored nodes of the same kind, its layout included, ranges, flags
// and payload, with elements and field values compared in turn. It checks more than value.Equal,
// which compares what a reader sees: Equal also tells a struct held as values from one held as
// pairs, a fresh node from a node that is not, and an element placed by a shift object from the
// node it targets, which tests of the representation pin. Box and non-node field values are
// compared with reflect.DeepEqual.
func Equal(a, b *valueimpl.Node) bool {
	ta, da := valueimpl.Follow(a, 0)
	tb, db := valueimpl.Follow(b, 0)
	if ta == nil || tb == nil {
		return ta == nil && tb == nil
	}
	if da != db || a.IsShift() != b.IsShift() {
		return false
	}
	x, y := ta.D(), tb.D()
	if x.Kind() != y.Kind() || x.Start != y.Start || x.End != y.End || x.Fresh() != y.Fresh() ||
		x.Terminal() != y.Terminal() || x.Labeled() != y.Labeled() || x.Text() != y.Text() ||
		x.IsBox() != y.IsBox() || x.Len() != y.Len() || x.NumFields() != y.NumFields() ||
		(!x.HasFields()) != (!y.HasFields()) {
		return false
	}
	if x.IsBox() && !reflect.DeepEqual(x.Box(), y.Box()) {
		return false
	}
	for i := range x.Len() {
		ex, dx := x.Elem(i)
		ey, dy := y.Elem(i)
		if dx != dy || !Equal(ex, ey) {
			return false
		}
	}
	for i := range x.NumFields() {
		f, g := x.FieldAt(i), y.FieldAt(i)
		if f.Name != g.Name {
			return false
		}
		nf, okf := f.Value.(*valueimpl.Node)
		ng, okg := g.Value.(*valueimpl.Node)
		if okf != okg || okf && !Equal(nf, ng) || !okf && !reflect.DeepEqual(f.Value, g.Value) {
			return false
		}
	}
	return true
}
