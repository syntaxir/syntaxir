// Package valuecount counts the values that a typed parse builds: the denominator of the instructions
// per value of design record 102 ("Performance and Results"), which the probe bench/value-instructions
// measures.
package valuecount

import "reflect"

// Count returns the number of distinct objects that v reaches through pointers to structs: in a
// result of a generated ParseValue, the values of struct types, of named node types, the nodes
// (TNode), and the error and missing values that recovery and insertion leave (Error, Missing). Two
// pointers to one address are one object, so a node reached as its named type and as the node it
// embeds counts once, and a value that two fields share counts once.
//
// Lists, strings, numbers and booleans are not counted: a list belongs to the struct or node that holds
// it, and a scalar is stored in one. Count follows slices, arrays, interfaces, maps and struct fields,
// unexported ones included, to find the objects that they hold. A pointer into the middle of another
// object would count as an object of its own; the values of generated parsers hold none.
func Count(v any) int {
	c := counter{seen: map[uintptr]bool{}}
	c.walk(reflect.ValueOf(v))
	return c.n
}

type counter struct {
	seen map[uintptr]bool
	n    int
}

func (c *counter) walk(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		e := v.Elem()
		if e.Kind() != reflect.Struct {
			c.walk(e)
			return
		}
		// A struct of size zero may share its address with any other; it holds nothing to count.
		if e.Type().Size() == 0 {
			return
		}
		at := v.Pointer()
		if c.seen[at] {
			return
		}
		c.seen[at] = true
		c.n++
		c.walk(e)
	case reflect.Interface:
		if !v.IsNil() {
			c.walk(v.Elem())
		}
	case reflect.Struct:
		for i := range v.NumField() {
			c.walk(v.Field(i))
		}
	case reflect.Slice, reflect.Array:
		if !elemsMayHold(v.Type().Elem()) {
			return
		}
		for i := range v.Len() {
			c.walk(v.Index(i))
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			c.walk(it.Key())
			c.walk(it.Value())
		}
	}
}

// elemsMayHold reports whether a value of type t may reach a pointer to a struct, so that a list of
// strings or numbers is not visited element by element.
func elemsMayHold(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map:
		return true
	case reflect.Slice, reflect.Array:
		return elemsMayHold(t.Elem())
	case reflect.Struct:
		for i := range t.NumField() {
			if elemsMayHold(t.Field(i).Type) {
				return true
			}
		}
	}
	return false
}
