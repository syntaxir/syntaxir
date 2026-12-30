// Package viewcheck compares the typed views of a generated Go parser with Documents against the
// plain typed values of the same text: every view method against the field, the element or the
// member of the plain value it reads, and Materialize against the plain value.
package viewcheck

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"syntaxir.dev/sxir/pkg/runtime/value"
)

var nodeType = reflect.TypeFor[value.Node]()

// tupleView matches the names of the tuple views.
var tupleView = regexp.MustCompile(`^Tuple[0-9]+View\[`)

// ownMethods are the methods that every view has besides those that read its value.
var ownMethods = map[string]bool{"IsValid": true, "Node": true, "Materialize": true, "Start": true, "End": true, "Span": true}

// Check reports the first difference between the view and the plain typed value plain, which
// ParseValue outside a Document returns for the same text.
func Check(view, plain any) (err error) {
	defer func() {
		if x := recover(); x != nil {
			err = fmt.Errorf("panic: %v", x)
		}
	}()
	return check(reflect.ValueOf(view), reflect.ValueOf(plain), "root")
}

// Equal reports whether the typed values a and b are equal as reflect.DeepEqual compares them, but
// with types that have the same name and form in different packages taken as one: the values of
// two parsers generated from one grammar into two packages, such as a parser and the reference
// that converts Node values, are Equal where they hold the same values.
func Equal(a, b any) bool {
	return equal(reflect.ValueOf(a), reflect.ValueOf(b), map[[2]uintptr]bool{})
}

// typeName returns the name of t without the paths of its packages, also in type arguments.
func typeName(t reflect.Type) string {
	return pkgPath.ReplaceAllString(t.String(), "")
}

// pkgPath matches the package qualifiers of a type string.
var pkgPath = regexp.MustCompile(`[A-Za-z0-9_./-]*\.`)

func equal(a, b reflect.Value, seen map[[2]uintptr]bool) bool {
	if !a.IsValid() || !b.IsValid() {
		return a.IsValid() == b.IsValid()
	}
	if a.Kind() != b.Kind() || typeName(a.Type()) != typeName(b.Type()) {
		return false
	}
	switch a.Kind() {
	case reflect.Pointer:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		k := [2]uintptr{a.Pointer(), b.Pointer()}
		if seen[k] {
			return true
		}
		seen[k] = true
		return equal(a.Elem(), b.Elem(), seen)
	case reflect.Interface:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		return equal(a.Elem(), b.Elem(), seen)
	case reflect.Slice:
		if a.IsNil() != b.IsNil() || a.Len() != b.Len() {
			return false
		}
		for i := range a.Len() {
			if !equal(a.Index(i), b.Index(i), seen) {
				return false
			}
		}
		return true
	case reflect.Array:
		for i := range a.Len() {
			if !equal(a.Index(i), b.Index(i), seen) {
				return false
			}
		}
		return true
	case reflect.Struct:
		if a.NumField() != b.NumField() {
			return false
		}
		for i := range a.NumField() {
			if a.Type().Field(i).Name != b.Type().Field(i).Name || !equal(a.Field(i), b.Field(i), seen) {
				return false
			}
		}
		return true
	case reflect.Map:
		if a.IsNil() != b.IsNil() || a.Len() != b.Len() {
			return false
		}
		// The typed values hold no maps; compare them as DeepEqual does where the types agree.
		return a.Type() == b.Type() && reflect.DeepEqual(a.Interface(), b.Interface())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return a.Int() == b.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return a.Uint() == b.Uint()
	case reflect.String:
		return a.String() == b.String()
	case reflect.Bool:
		return a.Bool() == b.Bool()
	case reflect.Float32, reflect.Float64:
		return a.Float() == b.Float()
	}
	return a.Type() == b.Type() && reflect.DeepEqual(a.Interface(), b.Interface())
}

// isNil reports whether the plain value p stands for nil: an invalid value, or a nil pointer,
// interface or slice.
func isNil(p reflect.Value) bool {
	if !p.IsValid() {
		return true
	}
	switch p.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map:
		return p.IsNil()
	}
	return false
}

func call(v reflect.Value, name string) []reflect.Value {
	return v.MethodByName(name).Call(nil)
}

func check(v, p reflect.Value, path string) error {
	vt := v.Type()
	switch {
	case vt == nodeType:
		return checkNode(v.Interface().(value.Node), p, path)
	case vt.Kind() == reflect.Int || vt.Kind() == reflect.String || vt.Kind() == reflect.Bool:
		if !p.IsValid() || !reflect.DeepEqual(v.Interface(), p.Interface()) {
			return fmt.Errorf("%s: view %v, plain %v", path, v, p)
		}
		return nil
	}
	if _, ok := vt.MethodByName("IsValid"); !ok {
		// Unit.
		if p.IsValid() && !p.IsZero() {
			return fmt.Errorf("%s: plain value %v of a view without IsValid", path, p)
		}
		return nil
	}
	valid := call(v, "IsValid")[0].Bool()
	if m := v.MethodByName("Materialize"); m.IsValid() && !valid {
		// The zero view materializes the zero value: nil where the plain value is nil.
		if got := m.Call(nil)[0]; !got.IsZero() {
			return fmt.Errorf("%s: the zero %s materializes %#v", path, vt.Name(), got.Interface())
		}
	}
	if p.IsValid() && p.Kind() == reflect.Interface {
		if !p.IsNil() && strings.HasSuffix(vt.Name(), "View") {
			return checkJoin(v, valid, p.Elem(), path)
		}
		p = p.Elem()
	} else if m, ok := vt.MethodByName("Materialize"); ok && m.Type.Out(0).Kind() == reflect.Interface && !isNil(p) {
		// A join view whose plain value lost its interface type, as a root does that Check takes as
		// any: p is the member.
		return checkJoin(v, valid, p, path)
	}
	name := vt.Name()
	switch {
	case strings.HasPrefix(name, "ListView["):
		if isNil(p) != !valid {
			return fmt.Errorf("%s: list view valid %v, plain nil %v", path, valid, isNil(p))
		}
		n := int(call(v, "Len")[0].Int())
		if !valid {
			return nil
		}
		if n != p.Len() {
			return fmt.Errorf("%s: list view of %d elements, plain list of %d", path, n, p.Len())
		}
		for i := range n {
			e := v.MethodByName("At").Call([]reflect.Value{reflect.ValueOf(i)})[0]
			if err := check(e, p.Index(i), fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
		// All yields the elements that At returns.
		seq := call(v, "All")[0]
		k := 0
		var allErr error
		yield := reflect.MakeFunc(seq.Type().In(0), func(args []reflect.Value) []reflect.Value {
			i := int(args[0].Int())
			if i != k || allErr != nil {
				allErr = fmt.Errorf("%s: All yields index %d, want %d", path, i, k)
				return []reflect.Value{reflect.ValueOf(false)}
			}
			if err := check(args[1], p.Index(i), fmt.Sprintf("%s.All[%d]", path, i)); err != nil {
				allErr = err
				return []reflect.Value{reflect.ValueOf(false)}
			}
			k++
			return []reflect.Value{reflect.ValueOf(true)}
		})
		seq.Call([]reflect.Value{yield})
		if allErr == nil && k != n {
			allErr = fmt.Errorf("%s: All yields %d elements, want %d", path, k, n)
		}
		return allErr
	case tupleView.MatchString(name):
		if p.IsValid() && p.Kind() == reflect.Pointer {
			// An optional tuple: nil where the view is zero.
			if p.IsNil() != !valid {
				return fmt.Errorf("%s: tuple view valid %v, plain nil %v", path, valid, p.IsNil())
			}
			if p.IsNil() {
				return nil
			}
			p = p.Elem()
		}
		if !valid {
			if p.IsValid() && !p.IsZero() {
				return fmt.Errorf("%s: zero tuple view, plain %v", path, p)
			}
		}
		for i := 0; ; i++ {
			m := v.MethodByName(fmt.Sprintf("E%d", i))
			if !m.IsValid() {
				return nil
			}
			if err := check(m.Call(nil)[0], p.Field(i), fmt.Sprintf("%s.E%d", path, i)); err != nil {
				return err
			}
		}
	}
	if isNil(p) != !valid {
		return fmt.Errorf("%s: %s valid %v, plain nil %v", path, name, valid, isNil(p))
	}
	if !valid {
		return nil
	}
	if p.Kind() == reflect.Pointer {
		if m := v.MethodByName("Materialize"); m.IsValid() {
			got := m.Call(nil)[0]
			if !Equal(got.Interface(), p.Interface()) {
				return fmt.Errorf("%s: Materialize %#v, plain %#v", path, got.Interface(), p.Interface())
			}
		}
		p = p.Elem()
	}
	if p.Kind() != reflect.Struct {
		return fmt.Errorf("%s: plain value %v of kind %s for the view %s", path, p, p.Kind(), name)
	}
	if _, ok := vt.MethodByName("Start"); ok {
		if s := p.FieldByName("Start"); s.IsValid() {
			if got := call(v, "Start")[0].Int(); got != s.Int() {
				return fmt.Errorf("%s: Start %d, plain %d", path, got, s.Int())
			}
			if got, want := call(v, "End")[0].Int(), p.FieldByName("End").Int(); got != want {
				return fmt.Errorf("%s: End %d, plain %d", path, got, want)
			}
		} else {
			return fmt.Errorf("%s: the view %s has Start, the plain value has no range", path, name)
		}
	}
	// Every plain field has a method, and every method reads its field.
	fieldOf := methodFields(p.Type())
	read := map[string]bool{}
	for i := range vt.NumMethod() {
		m := vt.Method(i)
		if ownMethods[m.Name] || m.Type.NumIn() != 1 {
			continue
		}
		fname, ok := fieldOf[m.Name]
		if !ok {
			return fmt.Errorf("%s: the method %s of %s reads no field of the plain value", path, m.Name, name)
		}
		field := p.FieldByName(fname)
		read[fname] = true
		out := v.Method(i).Call(nil)
		at := path + "." + m.Name
		if len(out) == 2 {
			// An optional scalar: the scalar and whether it is present.
			if field.IsNil() != !out[1].Bool() {
				return fmt.Errorf("%s: present %v, plain nil %v", at, out[1].Bool(), field.IsNil())
			}
			if !field.IsNil() && !reflect.DeepEqual(out[0].Interface(), field.Elem().Interface()) {
				return fmt.Errorf("%s: %v, plain %v", at, out[0], field.Elem())
			}
			continue
		}
		if err := check(out[0], field, at); err != nil {
			return err
		}
	}
	for _, f := range reflect.VisibleFields(p.Type()) {
		if !f.IsExported() || f.Anonymous || f.Name == "Start" || f.Name == "End" {
			continue
		}
		if !read[f.Name] {
			return fmt.Errorf("%s: no method of %s reads the field %s", path, name, f.Name)
		}
	}
	return nil
}

// methodFields maps the names of the view methods of the plain struct type t to the names of the
// fields they read: a field keeps its name, and a field named like a method of every view takes "_"
// suffixes until the name is neither such a method nor the name of another field.
func methodFields(t reflect.Type) map[string]string {
	var names []string
	taken := map[string]bool{}
	for _, f := range reflect.VisibleFields(t) {
		if !f.IsExported() || f.Anonymous || f.Name == "Start" || f.Name == "End" {
			continue
		}
		names = append(names, f.Name)
		if !ownMethods[f.Name] {
			taken[f.Name] = true
		}
	}
	out := map[string]string{}
	for _, n := range names {
		m := n
		if ownMethods[n] {
			for ownMethods[m] || taken[m] {
				m += "_"
			}
			taken[m] = true
		}
		out[m] = n
	}
	return out
}

// checkNode compares the Node n, the view of a value without a view type of its own, with the plain
// value p: present where p is not nil, with the range of p where p has one, and with the scalar of p
// where p is an int, a string or a bool.
func checkNode(n value.Node, p reflect.Value, path string) error {
	if isNil(p) != !n.IsValid() {
		return fmt.Errorf("%s: Node valid %v, plain value %v", path, n.IsValid(), p)
	}
	if !n.IsValid() {
		return nil
	}
	for p.Kind() == reflect.Interface || p.Kind() == reflect.Pointer {
		p = p.Elem()
	}
	switch p.Kind() {
	case reflect.Int, reflect.String, reflect.Bool:
		if got := n.Value(); !reflect.DeepEqual(got, p.Interface()) {
			return fmt.Errorf("%s: Node value %#v, plain %#v", path, got, p.Interface())
		}
	case reflect.Struct:
		if s := p.FieldByName("Start"); s.IsValid() && s.CanInt() {
			if n.Start() != int(s.Int()) || n.End() != int(p.FieldByName("End").Int()) {
				return fmt.Errorf("%s: Node range [%d, %d), plain [%d, %d)", path, n.Start(), n.End(), s.Int(), p.FieldByName("End").Int())
			}
		}
	}
	return nil
}

// memberMethod returns the name of the join view's method for a member of the plain type t.
func memberMethod(t reflect.Type) string {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	name := t.Name()
	if i := strings.IndexByte(name, '['); i >= 0 {
		// TNode[T]: the unnamed node members by the Go type of their value.
		arg := name[i+1 : len(name)-1]
		switch {
		case arg == "string":
			return "TNode"
		case arg == "interface {}":
			return "AnyNode"
		case strings.HasPrefix(arg, "[]"):
			return "ListNode"
		case strings.Contains(arg, "Tuple") || strings.Contains(arg, "Unit"):
			return "TupleNode"
		}
		return "OtherNode"
	}
	return name
}

// checkJoin compares the join view v with the non-nil plain member p.
func checkJoin(v reflect.Value, valid bool, p reflect.Value, path string) error {
	if !valid {
		return fmt.Errorf("%s: zero join view, plain %v", path, p.Type())
	}
	want := memberMethod(p.Type())
	found := ""
	vt := v.Type()
	for i := range vt.NumMethod() {
		m := vt.Method(i)
		if ownMethods[m.Name] || m.Type.NumIn() != 1 || m.Type.NumOut() != 2 || m.Type.Out(1).Kind() != reflect.Bool {
			continue
		}
		out := v.Method(i).Call(nil)
		if !out[1].Bool() {
			if !out[0].IsZero() {
				return fmt.Errorf("%s: the member method %s returns a view with false", path, m.Name)
			}
			continue
		}
		if found != "" {
			return fmt.Errorf("%s: the members %s and %s both match", path, found, m.Name)
		}
		found = m.Name
		if strings.TrimRight(m.Name, "_") != want {
			return fmt.Errorf("%s: member %s matches, the plain value is a %s", path, m.Name, p.Type())
		}
		if err := check(out[0], p, path+"."+m.Name); err != nil {
			return err
		}
	}
	if found == "" {
		return fmt.Errorf("%s: no member of %s matches the plain %s", path, vt.Name(), p.Type())
	}
	if m := v.MethodByName("Materialize"); m.IsValid() {
		got := m.Call(nil)[0]
		if !Equal(got.Interface(), p.Interface()) {
			return fmt.Errorf("%s: Materialize %#v, plain %#v", path, got.Interface(), p.Interface())
		}
	}
	if s := v.MethodByName("Start"); s.IsValid() {
		e := p
		if e.Kind() == reflect.Pointer {
			e = e.Elem()
		}
		if f := e.FieldByName("Start"); f.IsValid() && s.Call(nil)[0].Int() != f.Int() {
			return fmt.Errorf("%s: Start %d, plain %d", path, s.Call(nil)[0].Int(), f.Int())
		}
	}
	return nil
}
