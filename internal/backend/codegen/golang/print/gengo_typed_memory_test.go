package print_test

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// typedMemoryGrammar builds typed values of every kind that takes storage of its own: structs, lists,
// optional scalars, nodes of a named node type and lists and nodes of values without a static type.
const typedMemoryGrammar = `type Num = { Text string }
type Words = node[[]node[string]]
type Item = { Fn string; N *int; Nums []Num; W Words; G *node[_] }
rule main []Item = items:item* $$ => $items.Value
rule item Item = f:name "(" n:count? nums:num* ")" w:words g:grp? ";" => Item{Fn: text($f), N: $n, Nums: $nums.Value, W: $w, G: $g}
rule name = [a-z]+ #atomic
rule count int = "#" => 1
rule num Num = t:([0-9]+) "." => Num{Text: text($t)}
rule words Words = letter*
rule letter = [A-Z]
rule grp = "[" grp* name "]"`

// typedMemoryStreamGrammar has an element whose typed value is large beside the storage of the parse.
const typedMemoryStreamGrammar = `type Rec = { Words []node[string] }
rule main = ^^ items:record* #stream $$
rule record Rec = w:word* ";" => Rec{Words: $w.Value}
rule word = [a-z] #atomic`

// The Memory limit of a generated parser counts the typed values that it converts from nodes, and
// those that it builds directly, with the maps and the lists of pending work of the conversion, for
// every entry point that converts. A stream counts the values of one element while it converts it.
func TestGeneratedTypedValueMemory(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	dir := t.TempDir()
	files := map[string][]byte{"go.mod": []byte(codegentest.GoMod("mem"))}
	generate := func(pkg, grammar string, o common.GenOptions, consumer string) {
		g, err := parseTest(grammar)
		if err != nil {
			t.Fatal(err)
		}
		o.Package, o.Module, o.Start, o.Lib, o.Types = pkg, "mem/"+pkg, "main", common.LibImport, true
		out, err := codegentest.Generate(t, g, o)
		if err != nil {
			t.Fatal(err)
		}
		files[pkg+"/parser.go"] = codegentest.MergeGenerated(out)
		files[pkg+"/"+pkg+"_test.go"] = []byte("package " + pkg + "\n" + consumer)
	}
	generate("conv", typedMemoryGrammar, common.GenOptions{Document: true, NoOpt: []string{"typed-direct-rules"}}, typedMemoryConverted)
	generate("direct", typedMemoryGrammar, common.GenOptions{}, typedMemoryDirect)
	generate("stream", typedMemoryStreamGrammar, common.GenOptions{Stream: true}, typedMemoryStream)
	for name, data := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// typedMemoryReachable returns the bytes of the values that v reaches, a pointed value once and a
// list by its length, and the number of pointed structs. Strings and the values of interfaces
// themselves are not counted, as the count does not include them.
const typedMemoryReachable = `
func reachable(v any) (bytes, structs uint64) {
	seen := map[uintptr]bool{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer:
			if v.IsNil() || seen[v.Pointer()] {
				return
			}
			seen[v.Pointer()] = true
			bytes += uint64(v.Type().Elem().Size())
			if v.Elem().Kind() == reflect.Struct {
				structs++
			}
			walk(v.Elem())
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice:
			bytes += uint64(v.Len()) * uint64(v.Type().Elem().Size())
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Struct:
			for i := range v.NumField() {
				walk(v.Field(i))
			}
		}
	}
	walk(reflect.ValueOf(v))
	return bytes, structs
}

func input(n int) string {
	return strings.Repeat("ab(#1.22.333.)XYZ[[a]b];", n)
}
`

const typedMemoryConverted = `
import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)
` + memoryLimitHelpers + typedMemoryReachable + `
func TestConvertedValueMemory(t *testing.T) {
	for _, n := range []int{1, 8, 400} {
		text := input(n)
		tree := func(parse func(mem uint64) error) uint64 { return minMemory(t, parse) }
		ofString := tree(func(mem uint64) error { _, err := Parse(text, memory(mem)...); return err })
		ofReader := tree(func(mem uint64) error { _, err := ParseReader(strings.NewReader(text), memory(mem)...); return err })
		ofReaderAt := tree(func(mem uint64) error {
			_, err := ParseReaderAt(strings.NewReader(text), int64(len(text)), memory(mem)...)
			return err
		})
		for _, c := range []struct {
			name  string
			tree  uint64
			value func(mem uint64) (any, error)
		}{
			{"ParseValue", ofString, func(mem uint64) (any, error) { return ParseValue(text, memory(mem)...) }},
			{"ParseValueReader", ofReader, func(mem uint64) (any, error) {
				return ParseValueReader(strings.NewReader(text), memory(mem)...)
			}},
			{"ParseValueReaderAt", ofReaderAt, func(mem uint64) (any, error) {
				return ParseValueReaderAt(strings.NewReader(text), int64(len(text)), memory(mem)...)
			}},
			{"ParseRuleValue", ofString, func(mem uint64) (any, error) { return ParseRuleValue("main", text, memory(mem)...) }},
		} {
			name := fmt.Sprintf("%s/%d", c.name, n)
			v, err := c.value(Unlimited - 1)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			values, structs := reachable(v)
			m := minMemory(t, func(mem uint64) error { _, err := c.value(mem); return err })
			// Each converted struct has an entry of at least 24 bytes in a map of the converter.
			if want := c.tree + values + 24*structs; m < want {
				t.Errorf("%s: final count %d, want at least %d (tree %d, values %d, %d structs)", name, m, want, c.tree, values, structs)
			}
			var le *LimitError
			if _, err := c.value(c.tree); !errors.As(err, &le) || le.Kind != LimitMemory {
				t.Errorf("%s: limit %d, that of the tree: error %v, want LimitMemory", name, c.tree, err)
			}
			checkThreshold(t, name, m, func(mem uint64) error { _, err := c.value(mem); return err })
		}
		// A Document's ParseValue is a view over its tree and converts nothing.
		document := func(parse func(d *Document, o []ParseOption) error) uint64 {
			return minMemory(t, func(mem uint64) error {
				d, err := NewDocument(text)
				if err != nil {
					t.Fatal(err)
				}
				return parse(d, memory(mem))
			})
		}
		p := document(func(d *Document, o []ParseOption) error { _, err := d.Parse(o...); return err })
		v := document(func(d *Document, o []ParseOption) error { _, err := d.ParseValue(o...); return err })
		if p != v {
			t.Errorf("Document.ParseValue/%d: final count %d, that of Parse %d", n, v, p)
		}
	}
}

// The conversion of a value that nests past the converter's stack counts its pending work.
func TestConvertedDeepValueMemory(t *testing.T) {
	const depth = 3000
	text := "ab()" + strings.Repeat("[", depth) + strings.Repeat("a]", depth) + ";"
	tree := minMemory(t, func(mem uint64) error { _, err := Parse(text, memory(mem)...); return err })
	v, err := ParseValue(text)
	if err != nil {
		t.Fatal(err)
	}
	values, _ := reachable(v)
	parse := func(mem uint64) error { _, err := ParseValue(text, memory(mem)...); return err }
	if m := minMemory(t, parse); m < tree+values {
		t.Errorf("final count %d, want at least %d (tree %d, values %d)", m, tree+values, tree, values)
	}
}
`

const typedMemoryDirect = `
import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	rt "syntaxir.dev/sxir/pkg/runtime/libgo"
)
` + memoryLimitHelpers + typedMemoryReachable + `
// The storage of the direct path counts the public forms of the values without a static type, and the
// map of the public forms of the nodes of named types.
func TestDirectValueMemory(t *testing.T) {
	var start *rt.TRule
	for i := range trules {
		if trules[i] != nil && trules[i].Rule != nil && trules[i].Name == "main" {
			start = trules[i]
		}
	}
	for _, n := range []int{1, 8, 400} {
		a := &tslabs{}
		out, err := rt.TParse(start, input(n), nil, a, func(v any) any {
			a.result = true
			return rt.TPubIn(SXIRHooks, a, v)
		})
		if err != nil {
			t.Fatal(err)
		}
		values, _ := reachable(out)
		if got := a.MemoryBytes(); got < values {
			t.Errorf("%d items: the storage counts %d bytes, the values take %d", n, got, values)
		}
		named := len(a.named)
		if named != n {
			t.Fatalf("%d items: %d nodes of named types remembered", n, named)
		}
		before := a.MemoryBytes()
		a.named = nil
		if got, want := before-a.MemoryBytes(), uint64(named)*uint64(unsafe.Sizeof([2]any{})); got != want {
			t.Errorf("%d items: the map of named nodes counts %d bytes, want %d", n, got, want)
		}
		parse := func(mem uint64) error { _, err := ParseValue(input(n), memory(mem)...); return err }
		checkThreshold(t, fmt.Sprintf("ParseValue/%d", n), minMemory(t, parse), parse)
	}
}
`

const typedMemoryStream = `
import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)
` + memoryLimitHelpers + typedMemoryReachable + `
func TestStreamValueMemory(t *testing.T) {
	records := func(n int) string { return strings.Repeat(strings.Repeat("a", 300)+";", n) }
	nodes := func(n int) uint64 {
		return minMemory(t, func(mem uint64) error {
			return ParseStream(strings.NewReader(records(n)), func(Node) error { return nil }, memory(mem)...)
		})
	}
	var element uint64
	if err := ParseStreamValue(strings.NewReader(records(1)), func(v StreamValue) error {
		element, _ = reachable(v)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for name, parse := range map[string]func(n int, mem uint64) error{
		"ParseStreamValue": func(n int, mem uint64) error {
			return ParseStreamValue(strings.NewReader(records(n)), func(StreamValue) error { return nil }, memory(mem)...)
		},
		"IterateValue": func(n int, mem uint64) error {
			it, err := IterateValue(strings.NewReader(records(n)), memory(mem)...)
			if err != nil {
				return err
			}
			defer it.Close()
			for {
				if _, ok, err := it.Next(); !ok {
					return err
				}
			}
		},
	} {
		of := func(n int) uint64 { return minMemory(t, func(mem uint64) error { return parse(n, mem) }) }
		one := of(1)
		if want := nodes(1) + element; one < want {
			t.Errorf("%s: final count %d, want at least %d (nodes %d, value %d)", name, one, want, nodes(1), element)
		}
		var le *LimitError
		if err := parse(1, nodes(1)); !errors.As(err, &le) || le.Kind != LimitMemory {
			t.Errorf("%s: limit %d, that of the nodes: error %v, want LimitMemory", name, nodes(1), err)
		}
		checkThreshold(t, name, one, func(mem uint64) error { return parse(1, mem) })
		// The values of delivered elements are not counted: once the storage of the parse has
		// grown to its size for elements of this length, the count does not depend on how many
		// were delivered before.
		if few, many := of(10), of(100); few != many {
			t.Errorf("%s: final count %d for 10 elements, %d for 100 (a value is %d)", name, few, many, element)
		}
	}
}
`
