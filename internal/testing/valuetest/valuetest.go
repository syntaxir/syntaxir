// Package valuetest reads the elements of stored lists in tests that place no element at a
// distance (record 082): a read at a distance other than 0 is a failure of the test's premise.
package valuetest

import (
	"fmt"
	"iter"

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
	v, _ := x.D().Fields().Get(name)
	return v
}
