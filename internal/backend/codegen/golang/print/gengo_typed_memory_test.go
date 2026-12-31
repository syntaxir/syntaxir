package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/pass"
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
rule record Rec = w:word* deep* ";" => Rec{Words: $w.Value}
rule word = [a-z] #atomic
rule deep = "(" deep* ")"`

// typedMemoryPublishGrammar publishes one list at each of many places of a value without a static type: at
// the end of the parse, and in constructors during it.
const typedMemoryPublishGrammar = `type Box = { V _ }
rule main _ = x:elem* ";" ys:why* => map($ys.Value, (e) => $x)
rule wrapped _ = x:elem* ";" ys:why* => map($ys.Value, (e) => Box{V: $x})
rule elem = [a-z] #atomic
rule why = "Y" #atomic`

// typedMemoryReadGrammar reads struct fields at each of many places of an action, and keeps of what the
// reads make only its number.
const typedMemoryReadGrammar = `type S = { A int; B int; C int; D int; E int; F int; G int; H int }
type R = { L []string; Unset S; Set S; Name string; N int }
rule none _ = r:rec ys:why* => filter($ys.Value, (y) => "n" == "n")
rule operand _ = r:rec ys:why* => filter($ys.Value, (y) => $r.Name == "n")
rule operands _ = r:rec ys:why* => filter($ys.Value, (y) => $r.Name == $r.Name)
rule number _ = r:rec ys:why* => filter($ys.Value, (y) => $r.N == 1)
rule main int = r:rec ys:why* => len(map($ys.Value, (y) => $r.L))
rule unset int = r:rec ys:why* => len(map($ys.Value, (y) => $r.Unset))
rule set int = r:rec ys:why* => len(map($ys.Value, (y) => $r.Set))
rule texts _ = x:word* => map($x.Value, (e) => text(e))
rule joined _ = x:word* => map($x.Value, (e) => text(e) + "!")
rule constants _ = x:word* => map($x.Value, (e) => "a")
rule rec R = w:word* ";" => R{L: map($w.Value, (x) => text(x)), Set: S{A: 1}, Name: "n", N: 1}
rule word = [a-z] #atomic
rule why = "Y" #atomic`

// TestGeneratedTypedFieldReadSettings checks that a read of a field counts the same under every setting of
// the optimizations of typed Go with which the parser builds the values itself, the one that reads the
// operand of a comparison in another way included. Without typed-direct-rules the parser converts: its
// actions read the fields of nodes, which hold the values, so that a read of a set field makes and counts
// nothing. A read of an unset struct field makes a zero value in both: a struct of its Go type, or a node,
// each with its entry in the list of the structs that the action has made.
func TestGeneratedTypedFieldReadSettings(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	settings := []common.GenOptions{{}}
	names := []string{"default"}
	for _, f := range pass.Flags() {
		if f.ChangesOutput || !f.Backends.Has(pass.BackendTypedGo) {
			continue
		}
		o := common.GenOptions{NoOpt: []string{f.Name}}
		if f.Default == 0 {
			o = common.GenOptions{Opt: map[string]int{f.Name: 1}}
		}
		settings, names = append(settings, o), append(names, f.Name)
	}
	if !slices.Contains(names, "field-compare") {
		t.Fatalf("field-compare is not among the settings %v", names)
	}
	g, err := parseTest(typedMemoryReadGrammar)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	files := map[string][]byte{"go.mod": []byte(codegentest.GoMod("mem"))}
	var imports, parsers strings.Builder
	for i, o := range settings {
		pkg := fmt.Sprintf("s%d", i)
		o.Package, o.Module, o.Start, o.Lib, o.Types = pkg, "mem/"+pkg, "main", common.LibImport, true
		out, err := codegentest.Generate(t, g, o)
		if err != nil {
			t.Fatalf("%s: %v", names[i], err)
		}
		files[pkg+"/parser.go"] = codegentest.MergeGenerated(out)
		fmt.Fprintf(&imports, "\t%s \"mem/%s\"\n", pkg, pkg)
		fmt.Fprintf(&parsers, "\t{%q, func(rule, text string, mem uint64) error {\n\t\t_, err := %s.ParseRuleValue(rule, text, %[2]s.WithLimits(%[2]s.Limits{Compute: %[2]s.Unlimited, Memory: mem}))\n\t\treturn err\n\t}},\n", names[i], pkg)
	}
	files["settings_test.go"] = []byte("package mem\n\nimport (\n\t\"strings\"\n\t\"testing\"\n\t\"unsafe\"\n\n\trt \"syntaxir.dev/sxir/pkg/runtime/libgo\"\n" + imports.String() + ")\n\n" +
		"var parsers = []struct {\n\tname  string\n\tparse func(rule, text string, mem uint64) error\n}{\n" + parsers.String() + "}\n" + typedMemorySettings)
	for name, data := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// typedMemorySettings compares, for each setting, what each of the reads of n repetitions counts beyond the
// same parse without reads.
const typedMemorySettings = `
func TestSettings(t *testing.T) {
	// The nodes of a parse are counted by the chunk of 256, so that as many reads make whole chunks.
	const n = 256
	for _, p := range parsers {
		reads := func(rule string, n int) uint64 {
			text := strings.Repeat("a", n) + ";" + strings.Repeat("Y", n)
			lo, hi := uint64(0), uint64(1<<40)
			for hi-lo > 1 {
				if mid := lo + (hi-lo)/2; p.parse(rule, text, mid) == nil {
					hi = mid
				} else {
					lo = mid
				}
			}
			return hi
		}
		count := func(rule string) uint64 { return reads(rule, n) }
		none := count("none")
		for rule, want := range map[string]uint64{"operand": 16 * n, "operands": 32 * n, "number": 8 * n} {
			if p.name == "typed-direct-rules" {
				want = 0
			}
			if got := count(rule) - none; got != want {
				t.Errorf("%s: %s counts %d more than a parse without reads, want %d", p.name, rule, got, want)
			}
		}
		// S has eight ints. The made list holds values of the typed library, or pointers to nodes.
		zero := uint64(unsafe.Sizeof(s0.S{}) + unsafe.Sizeof(any(nil)))
		if p.name == "typed-direct-rules" {
			zero = uint64(unsafe.Sizeof(rt.Data{}) + unsafe.Sizeof(uintptr(0)))
		}
		// The structs that the input's own action makes take part of the list in both parses, so that the
		// count of one read is taken between two numbers of reads.
		if got := reads("unset", 2*n) - reads("set", 2*n) - (count("unset") - count("set")); got != zero*n {
			t.Errorf("%s: %d reads of an unset struct field count %d more than of a set one, want %d", p.name, n, got, zero*n)
		}
	}
}
`

// typedMemoryNestGrammar builds nodes of a named node type that hold others of it, whose conversion
// leaves pending work.
const typedMemoryNestGrammar = `type Tree = node[[]Tree]
rule main Tree = "(" t:kids ")" => $t
rule kids Tree = main*`

// The Memory limit of a generated parser counts the typed values that it converts from nodes, and
// those that it builds directly, with the maps and the lists of pending work of the conversion, for
// every entry point that converts, with every form of the chunks. A stream counts the values of one
// element while it converts it.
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
	forms := map[string]common.GenOptions{"": {}, "memory": {Optimize: "memory"}}
	for name, option := range map[string]string{
		"nobootstrap": "typed-output-bootstrap", "noobjects": "typed-object-slabs",
		"nolists": "typed-list-slabs", "nogrowth": "typed-chunk-growth",
	} {
		forms[name] = common.GenOptions{NoOpt: []string{option}}
	}
	for name, o := range forms {
		generate("direct"+name, typedMemoryGrammar, o, typedMemoryDirect)
		o.Document = true
		o.NoOpt = append(slices.Clone(o.NoOpt), "typed-direct-rules")
		generate("conv"+name, typedMemoryGrammar, o, typedMemoryConverted)
	}
	generate("stream", typedMemoryStreamGrammar, common.GenOptions{Stream: true}, typedMemoryStream)
	generate("publish", typedMemoryPublishGrammar, common.GenOptions{}, typedMemoryPublish)
	generate("read", typedMemoryReadGrammar, common.GenOptions{}, typedMemoryRead)
	generate("nest", typedMemoryNestGrammar, common.GenOptions{}, typedMemoryNest)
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
// list by its length, the boxes of the strings and lists that interfaces hold, and the number of pointed
// structs. The bytes of strings are not counted, as the count does not include them.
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
				if e := v.Elem(); e.Kind() == reflect.String || e.Kind() == reflect.Slice {
					bytes += uint64(e.Type().Size())
				}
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
	"unsafe"

	rt "syntaxir.dev/sxir/pkg/runtime/libgo"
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

// The converter counts exactly what a value without a static type takes, with its maps from nodes to
// values and its pending work.
func TestConverterStorage(t *testing.T) {
	var rule *rt.Rule
	for _, r := range rules {
		if r != nil && r.Name == "grp" {
			rule = r
		}
	}
	o, err := rt.ResolveOptions(sxirGrammar, nil)
	if err != nil {
		t.Fatal(err)
	}
	const depth = 3000
	for _, text := range []string{"[[a]b]", strings.Repeat("[", depth) + strings.Repeat("a]", depth)} {
		_, err := rt.RunParseConverted(rule, text, o, func(n *rt.StoredNode, c *rt.BudgetControl, err error) bool {
			if err != nil {
				t.Fatal(err)
			}
			a := &astConv{control: c}
			values, _ := reachable(a.toNode(n))
			matches := uint64(len(a.texts)) * uint64(unsafe.Sizeof(TNode[string]{}))
			if values != a.extra+matches {
				t.Errorf("%d bytes of input: the values take %d bytes, the converter counts %d and %d of string nodes", len(text), values, a.extra, matches)
			}
			term := func(name string, want uint64, drop func()) {
				before := a.MemoryBytes()
				drop()
				if got := before - a.MemoryBytes(); got != want || want == 0 {
					t.Errorf("%d bytes of input: %s counts %d bytes, want %d", len(text), name, got, want)
				}
			}
			entry := func(value uintptr) uint64 { return uint64(unsafe.Sizeof(rt.NodeRef{}) + value) }
			term("the map of string nodes", uint64(len(a.texts))*entry(unsafe.Sizeof((*TNode[string])(nil))), func() { a.texts = nil })
			term("the map of nodes", uint64(len(a.nodes))*entry(unsafe.Sizeof((*TNode[any])(nil))), func() { a.nodes = nil })
			if len(text) > depth {
				term("the pending work", uint64(a.laterPeak)*uint64(unsafe.Sizeof(func() {})), func() { a.laterPeak = 0 })
			}
			return true
		})
		if err != nil {
			t.Fatal(err)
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

// The values of an element are no longer counted once the callback has them: a large value does not add
// to the storage of the parse of the element after it.
func TestStreamValueReleasedBeforeTheNextElement(t *testing.T) {
	text := strings.Repeat("a", 2000) + ";a" + strings.Repeat("()", 20000) + ";"
	var values []uint64
	if err := ParseStreamValue(strings.NewReader(text), func(v StreamValue) error {
		n, _ := reachable(v)
		values = append(values, n)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	nodes := minMemory(t, func(mem uint64) error {
		return ParseStream(strings.NewReader(text), func(Node) error { return nil }, memory(mem)...)
	})
	converted := minMemory(t, func(mem uint64) error {
		return ParseStreamValue(strings.NewReader(text), func(StreamValue) error { return nil }, memory(mem)...)
	})
	if converted >= nodes+values[0]/2 {
		t.Errorf("final count %d, that of the nodes %d: the value of the first element, %d bytes, is still counted", converted, nodes, values[0])
	}
}
`

const typedMemoryPublish = `
import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
)
` + typedMemoryCancel + `
// Publication observes the limit while it goes, at the end of a parse and in its constructors: a parse
// whose values would take far more than the limit fails soon after it passes it.
func TestPublicationObservesTheLimit(t *testing.T) {
	const n = 1000
	text := strings.Repeat("a", n) + ";" + strings.Repeat("Y", n)
	const limit, near = 4 << 20, 1 << 20
	for _, rule := range []string{"main", "wrapped"} {
		if _, err := ParseRuleValue(rule, text); err != nil {
			t.Fatalf("%s: %v", rule, err)
		}
		_, err := ParseRuleValue(rule, text, WithLimits(Limits{Compute: Unlimited, Memory: limit}))
		var le *LimitError
		if !errors.As(err, &le) || le.Kind != LimitMemory {
			t.Errorf("%s: error %v, want LimitMemory", rule, err)
			continue
		}
		if le.Used > limit+near {
			t.Errorf("%s: the parse failed with %d bytes counted, limit %d: it was not checked while it published", rule, le.Used, limit)
		}
		checkContextFirst(t, rule, func(o ...ParseOption) error { _, err := ParseRuleValue(rule, text, o...); return err }, limit)
	}
}
`

// typedMemoryCancel is a context that is canceled at one of the checks that observe it while typed values
// are built.
const typedMemoryCancel = `
type observedContext struct {
	context.Context
	calls, cancelAt int
}

func (c *observedContext) Err() error {
	var pcs [32]uintptr
	frames := runtime.CallersFrames(pcs[:runtime.Callers(1, pcs[:])])
	for {
		f, more := frames.Next()
		if strings.HasSuffix(f.Function, ".(*BudgetControl).Observe") {
			c.calls++
			break
		}
		if !more {
			break
		}
	}
	if c.cancelAt != 0 && c.calls >= c.cancelAt {
		return context.Canceled
	}
	return nil
}

// checkContextFirst runs a parse that fails at its memory limit while it builds typed values, and then the
// same parse with a context that is canceled at the check that failed it.
func checkContextFirst(t *testing.T, name string, parse func(o ...ParseOption) error, limit uint64) {
	t.Helper()
	run := func(cancelAt int) (int, error) {
		base, cancel := context.WithCancel(context.Background())
		defer cancel()
		c := &observedContext{Context: base, cancelAt: cancelAt}
		err := parse(WithContext(c), WithLimits(Limits{Compute: Unlimited, Memory: limit}))
		return c.calls, err
	}
	calls, err := run(0)
	var le *LimitError
	if !errors.As(err, &le) || le.Kind != LimitMemory || calls == 0 {
		t.Errorf("%s: error %v after %d observations, want LimitMemory", name, err, calls)
		return
	}
	if _, err := run(calls); !errors.Is(err, context.Canceled) {
		t.Errorf("%s: a parse canceled and over its limit: %v, want the context's error", name, err)
	}
}
`

const typedMemoryRead = `
import (
	"context"
	"errors"
	"runtime"
	"fmt"
	"strings"
	"testing"
	"unsafe"
)
` + memoryLimitHelpers + typedMemoryCancel + `
// Reads in the loop of a built-in function observe the limit while they go.
func TestFieldReadObservesTheLimit(t *testing.T) {
	const n = 1000
	text := strings.Repeat("a", n) + ";" + strings.Repeat("Y", n)
	const limit, near = 4 << 20, 1 << 20
	_, err := ParseRuleValue("main", text, WithLimits(Limits{Compute: Unlimited, Memory: limit}))
	var le *LimitError
	if !errors.As(err, &le) || le.Kind != LimitMemory || le.Used > limit+near {
		t.Errorf("error %v, want LimitMemory soon after %d", err, limit)
	}
	checkContextFirst(t, "main", func(o ...ParseOption) error { _, err := ParseRuleValue("main", text, o...); return err }, limit)
}

// The box of a string that an action makes is counted.
func TestActionStringMemory(t *testing.T) {
	const n = 1000
	count := func(rule string) uint64 {
		return minMemory(t, func(mem uint64) error {
			_, err := ParseRuleValue(rule, strings.Repeat("a", n), memory(mem)...)
			return err
		})
	}
	constants, box := count("constants"), uint64(unsafe.Sizeof(""))
	// A concatenation boxes the string that it takes and the one that it makes, and counts its bytes.
	for rule, want := range map[string]uint64{"texts": n * box, "joined": n * (2*box + 2)} {
		if got := count(rule); got < constants+want {
			t.Errorf("%s: final count %d, that of constants %d; want %d more", rule, got, constants, want)
		}
	}
}

// The checks of a parse that builds typed values observe its context first, those at its end included.
func TestFinalCheckObservesTheContext(t *testing.T) {
	parse := func(o ...ParseOption) error { _, err := ParseRuleValue("constants", "aaaa", o...); return err }
	count := minMemory(t, func(mem uint64) error { return parse(memory(mem)...) })
	checkContextFirst(t, "constants", parse, count-1)
}

// What an action makes each time it reads a field of a struct is counted: the value of a list field, and
// the zero struct of an unset struct field.
func TestFieldReadMemory(t *testing.T) {
	const words, reads = 200, 200
	count := func(rule string, reads int) uint64 {
		text := strings.Repeat("a", words) + ";" + strings.Repeat("Y", reads)
		return minMemory(t, func(mem uint64) error { _, err := ParseRuleValue(rule, text, memory(mem)...); return err })
	}
	// A read of the list makes an array of the elements and the box of each string.
	each := uint64(words) * uint64(unsafe.Sizeof(any(nil))+unsafe.Sizeof(""))
	if got := count("main", 2*reads) - count("main", reads); got < reads*each {
		t.Errorf("%d more reads of a list of %d strings count %d bytes, want at least %d", reads, words, got, reads*each)
	}
	zero := uint64(unsafe.Sizeof(S{}))
	unset := count("unset", 2*reads) - count("unset", reads)
	set := count("set", 2*reads) - count("set", reads)
	if unset < set+reads*zero {
		t.Errorf("%d more reads count %d bytes of an unset struct field, %d of a set one; want %d more", reads, unset, set, reads*zero)
	}
}
`

const typedMemoryNest = `
import (
	"strings"
	"testing"

	rt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

// The storage of the direct path counts the pending work of the publication of nodes of named types that
// nest past the converter's stack.
func TestNestedNamedNodeMemory(t *testing.T) {
	const depth = 3000
	var start *rt.TRule
	for i := range trules {
		if trules[i] != nil && trules[i].Rule != nil && trules[i].Name == "main" {
			start = trules[i]
		}
	}
	a := &tslabs{}
	if _, err := rt.TParse(start, strings.Repeat("(", depth)+strings.Repeat(")", depth), nil, a, func(v any) any {
		a.result = true
		return rt.TPubIn(SXIRHooks, a, v)
	}); err != nil {
		t.Fatal(err)
	}
	walk := a.walk.MemoryBytes()
	before := a.MemoryBytes()
	a.walk = rt.TWalk{}
	if got := before - a.MemoryBytes(); got != walk || walk == 0 {
		t.Errorf("the pending work takes %d bytes, of which the storage counts %d", walk, got)
	}
}
`
