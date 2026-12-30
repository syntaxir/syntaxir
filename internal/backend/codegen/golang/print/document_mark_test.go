package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// markCases are the places where a node that a memo entry or a record of a Document holds comes back into a
// parse as a value: each grammar once wrote such a node there to clear its mark (value.Data.Fresh). The edits
// replace the text from start to end in positions.
var markCases = []struct {
	name, grammar, text, edits string
}{
	{"action", `rule main = stmt* $$
rule stmt = mark / semi
rule mark = w:word [0-9]* "!" => $w
rule semi = w:word [0-9]* ";" => $w
rule word = [a-z]+`, "ab12;cd34!ef;", `{3, 4, "7"}, {4, 5, "!"}, {0, 0, "q;"}`},
	{"element", `rule main = stmt* $$
rule stmt = mark / semi
rule mark = w:pair "!" => $w[1]
rule semi = w:pair ";" => $w[1]
rule pair = [a-z]+ "."`, "ab.;cd.!ef.;", `{3, 4, "!"}, {7, 8, ";"}, {0, 0, "q.;"}`},
	{"hidden", `rule main = stmt* $$
rule stmt = _q "!" / _p
rule _p = _q
rule _q = -"<" _p -">" ";" / word ";"
rule word = [a-z]+`, "ab;!<cd;>;!ef;", `{3, 4, ""}, {9, 10, ""}, {0, 0, "q;!"}`},
	{"runs", `rule main = line* [!?] $$
rule line = &(l:item* "!") item / &(l:item* "?") item
rule item = w:word [,.] => $w
rule word = [a-z]+`, strings.Repeat("a,b.c,", 16) + "!", `{96, 97, "?"}, {0, 0, "z,"}, {98, 99, "!"}`},
	{"scan", `rule main = line* [!?] $$
rule line = &([a-z,.]* "!") item / &([a-z,.]* "?") item
rule item = w:word [,.] => $w
rule word = [a-z]+`, strings.Repeat("a,b.c,", 16) + "!", `{96, 97, "?"}, {0, 0, "z,"}, {98, 99, "!"}`},
	{"operators", `rule main = (e:expr ";")* $$
rule expr = #operators { operand num; level { infix left plus } }
rule plus = "+" " "
rule num = [0-9]+`, "1+ 2;3+ 4;", `{3, 4, "8"}, {0, 0, "9;"}, {10, 11, "2"}`},
	{"choices", `rule main = item* $$
rule item = a:(x:word "," / "(" word* ")")? ";" / (word / "." / -"#") "!" / [0-9]+
rule word = [a-z]+`, "ab,;(cdef);gh!.!#!12;", `{0, 1, "z"}, {4, 5, "("}, {13, 14, "!"}, {0, 0, ";"}`},
	{"recover", `rule main = (stmt #recover(skip=[^;]* ";"))* $$
rule stmt = word "=" word ";"
rule word = [a-z]+`, "a=b;c=;d=e;", `{0, 1, "z"}, {6, 6, "f"}, {0, 0, "q;"}`},
	{"typed", `type Name = node[string]
type T = node[_]
rule main = (item [0-9]* ";")* $$
rule item T = whole [0-9]* "!" / inner "." / whole
rule inner T = w:whole [0-9]* => $w[1]
rule whole = name ("=" name)
rule name Name = [a-z]+ #atomic`, "a=b;c=d.;e=f1!;", `{3, 3, "2"}, {8, 9, ""}, {0, 0, "q=q;"}, {12, 12, "."}`},
	{"splice", `rule main = "1"+ c $$ / "2"+ b "." $$
rule c = _p "."
rule b = _p
rule _p = word ";" word
rule word = [a-z]+`, "1ab;cd.", `{0, 1, "22"}, {0, 2, "1"}`},
}

// TestDocumentNodesKeepNoMark checks, on every Go backend, that no node that a Document or its results hold has
// the mark of a node that its rule still owns, that the trees of the edits are those of parses from scratch, and,
// with the race detector, that a parse writes no node of an earlier tree, which another goroutine may read
// (spec/runtime/documents.md).
func TestDocumentNodesKeepNoMark(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds a module of generated Documents")
	}
	dir := t.TempDir()
	write := func(name, data string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("documentmark", codegentest.ModuleRoot()))
	write("walk/walk.go", markWalker)
	for _, c := range markCases {
		src := "@start\n" + c.grammar
		if i := strings.Index(c.grammar, "rule main"); i > 0 {
			src = c.grammar[:i] + "@start\n" + c.grammar[i:]
		}
		g, err := parseTest(src)
		if err != nil {
			t.Fatal(c.name, err)
		}
		for _, route := range []string{"node", "direct", "convert"} {
			name := c.name + "_" + route
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: name, Start: "main", Document: true, Types: route != "node", NoOpt: codegentest.ConvertIf(route == "convert")})
			if err != nil {
				t.Fatal(name, err)
			}
			write(name+"/parser.go", string(code))
			routes := `func(s string) walk.Document { d, err := NewDocument(s); return walk.Generated(t, d, err, d.Parse) },`
			if route == "node" {
				routes += fmt.Sprintf("\nfunc(s string) walk.Document { return walk.Engine(t, compiler.Compile, %[1]q, s) },\nfunc(s string) walk.Document { return walk.Engine(t, compiler.NewReferenceParser, %[1]q, s) },", src)
			} else {
				routes += "\nfunc(s string) walk.Document { d, err := NewDocument(s); return walk.Generated(t, d, err, d.ParseValue) },"
			}
			consumer := strings.NewReplacer("PACKAGE", name, "ROUTES", routes, "TEXT", fmt.Sprintf("%q", c.text), "EDITS", c.edits).Replace(markConsumer)
			if route != "node" {
				consumer = strings.Replace(consumer, "\t\"syntaxir.dev/sxir/pkg/compiler\"\n", "", 1)
			}
			write(name+"/mark_test.go", consumer)
		}
	}
	cmd := childexec.Command("go", "test", "-race", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("marks of the nodes of Documents: %v\n%s", err, out)
	}
}

const markConsumer = `package PACKAGE

import (
	"testing"

	"documentmark/walk"
	"syntaxir.dev/sxir/pkg/compiler"
)

func TestMark(t *testing.T) {
	for i, open := range []func(string) walk.Document{
		ROUTES
	} {
		walk.Session(t, i, open, TEXT, []walk.Edit{EDITS})
	}
}
`

// markWalker is the package of the module that runs the sessions and looks for marked nodes.
const markWalker = `package walk

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
	"syntaxir.dev/sxir/pkg/runtime"
	impl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

type Edit struct {
	Start, End int
	Text       string
}

// Document is a Document, whose state holds the entries and the records, with its parse.
type Document struct {
	State interface{ Edit(int, int, string) error }
	Parse func() (any, error)
}

func Generated[R any](t *testing.T, d interface{ Edit(int, int, string) error }, err error, parse func(...runtime.ParseOption) (R, error)) Document {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return Document{d, func() (any, error) { return parse() }}
}

func Engine(t *testing.T, compile func(grammar.Source, ...compiler.Option) (runtime.Parser, error), src, text string) Document {
	t.Helper()
	p, err := compile(grammar.FromString("g.sxir", src), compiler.WithStart("main"), compiler.WithSourceInfo())
	if err != nil {
		t.Fatal(err)
	}
	d, err := p.NewDocument(text)
	return Generated(t, d, err, d.Parse)
}

func Session(t *testing.T, route int, open func(string) Document, text string, edits []Edit) {
	t.Helper()
	// A recovered parse returns a tree and the errors.
	parse := func(d Document) (any, string) {
		t.Helper()
		v, err := d.Parse()
		return v, fmt.Sprint(err)
	}
	d := open(text)
	first, _ := parse(d)
	want, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	// The reader gives no sign to the parses, so that the race detector sees no order between the two.
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 20 {
			if got, err := json.Marshal(first); err != nil || string(got) != string(want) {
				t.Errorf("route %d: the first tree changed: %v\n%s\n%s", route, err, got, want)
				return
			}
			w := walker{t: t, seen: map[seen]bool{}}
			w.walk(reflect.ValueOf(first), "first result") // reads the marks too
		}
	})
	defer wg.Wait()
	for i, e := range edits {
		if err := d.State.Edit(e.Start, e.End, e.Text); err != nil {
			t.Fatal(err)
		}
		b := []rune(text)
		text = string(b[:e.Start]) + e.Text + string(b[e.End:])
		v, errs := parse(d)
		s, wantErrs := parse(open(text))
		got, _ := json.Marshal(v)
		want, _ := json.Marshal(s)
		if string(got) != string(want) || errs != wantErrs {
			t.Errorf("route %d, edit %d: tree\n%s\n%s\nfrom scratch\n%s\n%s", route, i, got, errs, want, wantErrs)
		}
		if len(got) < 10 {
			t.Fatalf("route %d, edit %d: no tree: %s, %s", route, i, got, errs)
		}
		// The values that ParseValue returns have no marks of their own; the Document holds the nodes they
		// were made from.
		walker := walker{t: t, seen: map[seen]bool{}}
		walker.walk(reflect.ValueOf(v), "result")
		walker.seen, walker.nodes = map[seen]bool{}, 0
		walker.walk(reflect.ValueOf(d.State), "document")
		if walker.nodes == 0 {
			t.Fatalf("route %d, edit %d: found no node in the Document", route, i)
		}
	}
}

type seen struct {
	p unsafe.Pointer
	t reflect.Type
}

type walker struct {
	t     *testing.T
	seen  map[seen]bool
	nodes int
}

// walk looks at every node that v reaches.
func (w *walker) walk(v reflect.Value, path string) {
	if len(path) > 2000 {
		path = path[:2000]
	}
	switch v.Kind() {
	case reflect.Interface:
		if !v.IsNil() {
			w.walk(v.Elem(), path)
		}
	case reflect.Pointer:
		k := seen{v.UnsafePointer(), v.Type()}
		if v.IsNil() || w.seen[k] {
			return
		}
		w.seen[k] = true
		if n, ok := reflect.NewAt(v.Type(), unsafe.Pointer(&k.p)).Elem().Interface().(*impl.Node); ok {
			w.node(n, path)
			return
		}
		w.walk(v.Elem(), path)
	case reflect.Struct:
		t := v.Type()
		if v.CanAddr() && t == reflect.TypeFor[impl.Node]() {
			w.node((*impl.Node)(unsafe.Pointer(v.UnsafeAddr())), path)
			return
		}
		for i := range v.NumField() {
			f := v.Field(i)
			if t.Field(i).Name == "fresh" && f.Kind() == reflect.Bool {
				w.nodes++
				if f.Bool() {
					w.t.Errorf("%s holds a marked %s", path, t)
				}
			}
			w.walk(f, path+"."+t.Field(i).Name)
		}
	case reflect.Slice, reflect.Array:
		switch v.Type().Elem().Kind() {
		case reflect.Pointer, reflect.Interface, reflect.Struct, reflect.Slice, reflect.Array, reflect.Map:
			for i := range v.Len() {
				w.walk(v.Index(i), path+"[]")
			}
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			w.walk(it.Value(), path+"{}")
		}
	}
}

func (w *walker) node(n *impl.Node, path string) {
	d := (*impl.Data[impl.Node])(unsafe.Pointer(n))
	w.nodes++
	if d.Fresh() {
		w.t.Errorf("%s holds a marked node of the range [%d, %d)", path, d.Start, d.End)
	}
	if t := impl.Target(n); t != n {
		w.walk(reflect.ValueOf(t), path+"/target")
		return
	}
	if d.IsBox() {
		w.walk(reflect.ValueOf(d.Box()), path+"/box")
		return
	}
	for _, r := range d.All() {
		w.walk(reflect.ValueOf(r.Node), path+"/elem")
	}
	for _, v := range d.AllFields() {
		if v != nil {
			w.walk(reflect.ValueOf(v), path+"/field")
		}
	}
}
`
