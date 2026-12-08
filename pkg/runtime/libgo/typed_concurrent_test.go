package libgo_test

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
	"unsafe"

	"syntaxir.dev/sxir/internal/bench/inputs"
	csvp "syntaxir.dev/sxir/internal/bench/parsers/csv"
	jsonp "syntaxir.dev/sxir/internal/bench/parsers/json"
	minip "syntaxir.dev/sxir/internal/bench/parsers/minilangtdoc"
	xmlp "syntaxir.dev/sxir/internal/bench/parsers/xml"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// TestTypedParsesConcurrent parses with one typed parser on many goroutines at once, inputs of
// different sizes in turn so that pooled parsers reuse the match cells and chunks of larger and smaller
// parses, and checks every result against a parse of the same input alone. Run it under the race
// detector (go test -race) to check that the scratch a parser keeps for later parses, the match cells
// included, is not shared between parses.
func TestTypedParsesConcurrent(t *testing.T) {
	type parser = func(string, ...sxirruntime.ParseOption) (any, error)
	subjects := []struct {
		name   string
		parse  parser
		inputs []string
	}{
		{"json", wrap(jsonp.ParseValue), []string{inputs.JSONInput(1 << 10), inputs.JSONInput(16 << 10), `[1, "a", {"b": null}]`}},
		{"xml", wrap(xmlp.ParseValue), []string{inputs.XMLInput(1 << 10), inputs.XMLInput(16 << 10)}},
		{"csv", wrap(csvp.ParseValue), []string{inputs.CSVInput(10), inputs.CSVInput(200)}},
	}
	for _, s := range subjects {
		t.Run(s.name, func(t *testing.T) {
			want := make([]any, len(s.inputs))
			for i, in := range s.inputs {
				v, err := s.parse(in)
				if err != nil {
					t.Fatalf("input %d: %v", i, err)
				}
				want[i] = v
			}
			const goroutines, rounds = 8, 6
			var wg sync.WaitGroup
			errs := make(chan error, goroutines*rounds)
			for g := range goroutines {
				wg.Go(func() {
					for r := range rounds {
						i := (g + r) % len(s.inputs)
						v, err := s.parse(s.inputs[i])
						if err != nil {
							errs <- fmt.Errorf("goroutine %d, input %d: %v", g, i, err)
						} else if !reflect.DeepEqual(v, want[i]) {
							errs <- fmt.Errorf("goroutine %d, input %d: the result differs from the parse alone", g, i)
						}
					}
				})
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				t.Error(err)
			}
		})
	}
}

// TestTypedResultsOutliveTheParser checks that a typed result shares no storage with the parser that
// built it, which a comparison of two results (TestTypedParsesConcurrent) cannot show, as both would
// change alike. Each string node of the result holds the text of its range of the input, so a node that
// the parser cleared when it was pooled, or overwrote later, is caught against the input itself; and a
// deep copy of the result still equals it after the same parser has parsed other inputs, which reuse
// its pooled scratch, the match cells included.
func TestTypedResultsOutliveTheParser(t *testing.T) {
	subjects := []struct {
		name   string
		parse  func(string, ...sxirruntime.ParseOption) (any, error)
		first  string
		others []string
	}{
		{"json", wrap(jsonp.ParseValue), inputs.JSONInput(4 << 10), []string{inputs.JSONInput(16 << 10), `["b", {"c": "d"}]`}},
		{"xml", wrap(xmlp.ParseValue), inputs.XMLInput(4 << 10), []string{inputs.XMLInput(16 << 10)}},
		{"csv", wrap(csvp.ParseValue), inputs.CSVInput(50), []string{inputs.CSVInput(300)}},
	}
	for _, s := range subjects {
		t.Run(s.name, func(t *testing.T) {
			v, err := s.parse(s.first)
			if err != nil {
				t.Fatal(err)
			}
			checkStringNodes(t, s.first, v)
			kept := deepCopy(reflect.ValueOf(v), map[uintptr]reflect.Value{}).Interface()
			if !reflect.DeepEqual(v, kept) {
				t.Fatal("the copy differs from the result before any other parse")
			}
			for range 3 {
				for _, in := range s.others {
					if _, err := s.parse(in); err != nil {
						t.Fatal(err)
					}
				}
			}
			if !reflect.DeepEqual(v, kept) {
				t.Error("the result changed when its parser parsed other inputs")
			}
		})
	}
}

// TestTypedDocumentKeepsEarlierResults checks that a reparse of a typed Document after an edit leaves
// the result of the parse before it unchanged, although the two share values and memo entries: the
// reparse moves the values it reuses past the edit as copies, and sets no range of a cell that an
// earlier result reaches through its published node (TMatch.TSetSpan). The new result holds the text of
// its ranges of the edited text.
func TestTypedDocumentKeepsEarlierResults(t *testing.T) {
	text := inputs.MinilangInput(40, 0)
	doc, err := minip.NewDocument(text)
	if err != nil {
		t.Fatal(err)
	}
	first, err := doc.ParseValue()
	if err != nil {
		t.Fatal(err)
	}
	checkStringNodes(t, text, first)
	kept := deepCopy(reflect.ValueOf(first), map[uintptr]reflect.Value{}).Interface()
	for i, at := range []int{len(text) / 2, len(text) / 4, 3 * len(text) / 4} {
		// The Document counts code points, and the words of the text need not be ASCII.
		at = utf8.RuneCountInString(doc.Text()[:strings.LastIndex(doc.Text()[:at], "// function")])
		if err := doc.Edit(at, at, "fn g(a) {\n    let t = \"edit\";\n    return a;\n}\n"); err != nil {
			t.Fatal(err)
		}
		v, err := doc.ParseValue()
		if err != nil {
			t.Fatalf("edit %d: %v", i, err)
		}
		checkStringNodes(t, doc.Text(), v)
	}
	if !reflect.DeepEqual(first, kept) {
		t.Error("reparses of the Document changed the result of the parse before them")
	}
}

// checkStringNodes checks that every string node in v holds the text of its range of input, in code
// points, and that v holds a non-empty one.
func checkStringNodes(t *testing.T, input string, v any) {
	t.Helper()
	runes := []rune(input)
	var nodes, nonEmpty int
	var walk func(reflect.Value)
	seen := map[uintptr]bool{}
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer:
			if v.IsNil() || seen[v.Pointer()] {
				return
			}
			seen[v.Pointer()] = true
			walk(v.Elem())
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Struct:
			if v.Type().Name() == "TNode[string]" {
				text := v.Field(0).String()
				start, end := int(v.Field(1).Field(0).Int()), int(v.Field(1).Field(1).Int())
				nodes++
				if text != "" {
					nonEmpty++
				}
				if start < 0 || start > end || end > len(runes) || string(runes[start:end]) != text {
					t.Errorf("string node %q at %d..%d does not hold its text of the input", text, start, end)
				}
				return
			}
			for i := range v.NumField() {
				walk(v.Field(i))
			}
		}
	}
	walk(reflect.ValueOf(v))
	if nonEmpty == 0 {
		t.Errorf("no non-empty string node among %d", nodes)
	}
}

// deepCopy copies v and everything it points to, unexported fields included, keeping shared pointers
// shared.
func deepCopy(v reflect.Value, seen map[uintptr]reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		if c, ok := seen[v.Pointer()]; ok && c.Type() == v.Type() {
			return c
		}
		c := reflect.New(v.Type().Elem())
		seen[v.Pointer()] = c
		c.Elem().Set(deepCopy(v.Elem(), seen))
		return c
	case reflect.Interface:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		c := reflect.New(v.Type()).Elem()
		c.Set(deepCopy(v.Elem(), seen))
		return c
	case reflect.Slice:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		c := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := range v.Len() {
			c.Index(i).Set(deepCopy(v.Index(i), seen))
		}
		return c
	case reflect.Array:
		c := reflect.New(v.Type()).Elem()
		for i := range v.Len() {
			c.Index(i).Set(deepCopy(v.Index(i), seen))
		}
		return c
	case reflect.Map:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		c := reflect.MakeMapWithSize(v.Type(), v.Len())
		for it := v.MapRange(); it.Next(); {
			c.SetMapIndex(deepCopy(it.Key(), seen), deepCopy(it.Value(), seen))
		}
		return c
	case reflect.Struct:
		if !v.CanAddr() { // reached through an interface: make its fields addressable
			a := reflect.New(v.Type()).Elem()
			a.Set(v)
			v = a
		}
		c := reflect.New(v.Type()).Elem()
		for i := range v.NumField() {
			f := v.Field(i)
			if !f.CanInterface() {
				f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
			}
			reflect.NewAt(f.Type(), unsafe.Pointer(c.Field(i).UnsafeAddr())).Elem().Set(deepCopy(f, seen))
		}
		return c
	case reflect.String:
		// A string may point into storage that the parser reuses; copy its bytes.
		c := reflect.New(v.Type()).Elem()
		c.SetString(string([]byte(v.String())))
		return c
	default:
		c := reflect.New(v.Type()).Elem()
		c.Set(v)
		return c
	}
}

func wrap[T any](f func(string, ...sxirruntime.ParseOption) (T, error)) func(string, ...sxirruntime.ParseOption) (any, error) {
	return func(s string, o ...sxirruntime.ParseOption) (any, error) { return f(s, o...) }
}
