package print_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestDocumentNodesKeepNoMark checks, on every Go backend, that no node that a Document or its results hold has
// the mark of a node that its rule still owns, that the trees of the edits are those of parses from scratch, and,
// with the race detector, that a parse writes no node of an earlier tree, which another goroutine may read
// (spec/runtime/documents.md). The route settings has the ends of rules and lines of their own and the forms of
// Operators Rules that the settings of a Node parser add. Its controls are parsers whose ends leave the mark of the
// value of a rule, or of an operand line, which the walk must find.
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
	controls := []struct{ grammar, name, from string }{
		{"ends", "rule", "p.FinishScope("},
		{"lines", "line", "p.FinishLine("},
	}
	for _, c := range codegentest.MarkCases() {
		src := c.Source()
		var edits strings.Builder
		for _, e := range c.Edits {
			fmt.Fprintf(&edits, "{%d, %d, %q}, ", e.Start, e.End, e.Text)
		}
		g, err := parseTest(src)
		if err != nil {
			t.Fatal(c.Name, err)
		}
		for _, route := range []string{"node", "settings", "direct", "convert"} {
			name := c.Name + "_" + route
			opts := common.GenOptions{Package: name, Start: "main", Document: true, Types: route != "node" && route != "settings", NoOpt: codegentest.ConvertIf(route == "convert")}
			if route == "settings" {
				opts.SourceInfo = true
				opts = nodeSettings(opts)
			}
			code, err := codegentest.GenerateCode(t, g, opts)
			if err != nil {
				t.Fatal(name, err)
			}
			if route == "settings" {
				for _, m := range controls {
					if m.grammar != c.Name {
						continue
					}
					mutant := bytes.ReplaceAll(code, []byte(m.from), []byte("keepMark(p, "))
					if bytes.Equal(mutant, code) {
						t.Fatalf("no %s in the parser of %s", m.from, c.Name)
					}
					mutant = bytes.Replace(mutant, []byte("package "+name), []byte("package control_"+m.name), 1)
					mutant = append(mutant, "\nfunc keepMark(_ *rt.Parser, _ *rt.Rule, v *rt.StoredNode) *rt.StoredNode { return v }\n"...)
					write("control_"+m.name+"/parser.go", string(mutant))
					consumer := strings.NewReplacer("PACKAGE", "control_"+m.name, "ROUTES", generated, "TEXT", fmt.Sprintf("%q", c.Text), "EDITS", edits.String()).Replace(markConsumer)
					write("control_"+m.name+"/mark_test.go", strings.Replace(consumer, "\t\"syntaxir.dev/sxir/pkg/compiler\"\n", "", 1))
				}
			}
			write(name+"/parser.go", string(code))
			routes := generated
			switch route {
			case "settings":
			case "node":
				routes += fmt.Sprintf("\nfunc(s string) walk.Document { return walk.Engine(t, compiler.Compile, %[1]q, s) },\nfunc(s string) walk.Document { return walk.Engine(t, compiler.NewReferenceParser, %[1]q, s) },", src)
			default:
				routes += "\nfunc(s string) walk.Document { d, err := NewDocument(s); return walk.Typed(t, d, err, d.ParseValue, MaterializeValue) },"
			}
			consumer := strings.NewReplacer("PACKAGE", name, "ROUTES", routes, "TEXT", fmt.Sprintf("%q", c.Text), "EDITS", edits.String()).Replace(markConsumer)
			if route != "node" {
				consumer = strings.Replace(consumer, "\t\"syntaxir.dev/sxir/pkg/compiler\"\n", "", 1)
			}
			write(name+"/mark_test.go", consumer)
		}
	}
	args := []string{"test", "-race", "-count=1"}
	for _, c := range codegentest.MarkCases() {
		args = append(args, "./"+c.Name+"_...")
	}
	cmd := childexec.Command("go", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("marks of the nodes of Documents: %v\n%s", err, out)
	}
	for _, m := range controls {
		cmd := childexec.Command("go", "test", "-count=1", "./control_"+m.name)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err == nil || !bytes.Contains(out, []byte("holds a marked node")) {
			t.Errorf("the walk finds no mark that the end of a %s leaves: %v\n%s", m.name, err, out)
		}
	}
}

// droppedMark matches the mark of a node where a parser makes it, in the forms of a terminal and of the other nodes.
var droppedMark = regexp.MustCompile(`\|rt\.FlagOwn\b|(\bp\.New(?:Node|Match)\w*\(.*), true\)`)

// TestMarkedNodesMatchEngine compares the nodes of generated parsers on codegentest.MarkCorpus with those of the
// engine, which finds a node that misses its mark: TestDocumentNodesKeepNoMark finds only a mark that stays. Its
// controls are parsers that drop the marks where they make the nodes, with the ends of rules in place and as
// functions of their own.
func TestMarkedNodesMatchEngine(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated code")
	}
	codegentest.EachMode(t, testMarkedNodesMatchEngine)
}

func testMarkedNodesMatchEngine(t *testing.T) {
	cases := codegentest.MarkCorpus()
	for _, opts := range []common.GenOptions{{SourceInfo: true}, nodeSettings(common.GenOptions{SourceInfo: true})} {
		codegentest.GeneratedParsersCorpus(t, "go", cases, opts)
		var dropped atomic.Bool
		drop := func(code []byte) []byte {
			out := droppedMark.ReplaceAllFunc(code, func(m []byte) []byte {
				if bytes.HasPrefix(m, []byte("|")) {
					return nil
				}
				return slices.Concat(bytes.TrimSuffix(m, []byte("true)")), []byte("false)"))
			})
			if !bytes.Equal(out, code) {
				dropped.Store(true)
			}
			return out
		}
		if got := codegentest.GeneratedParsersMismatches(t, "go", cases, opts, drop); !dropped.Load() || len(got) == 0 {
			t.Errorf("settings %v: the comparison finds no missing mark (a mark was dropped: %t)", opts.Opt, dropped.Load())
		}
	}
	codegentest.GeneratedTypesCorpus(t, "go", cases, codegentest.ConvertRoute())
}

// generated is the route of a parser with NewDocument and Parse.
const generated = `func(s string) walk.Document { d, err := NewDocument(s); return walk.Generated(t, d, err, d.Parse) },`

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

// Document is a Document, whose state holds the entries and the records, with its parse. Plain gives the value of a
// result to write out: a view of typed values reads them from the nodes of the result, and they are the plain ones.
type Document struct {
	State interface{ Edit(int, int, string) error }
	Parse func() (any, error)
	Plain func(any) any
}

func Generated[R any](t *testing.T, d interface{ Edit(int, int, string) error }, err error, parse func(...runtime.ParseOption) (R, error)) Document {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return Document{d, func() (any, error) { return parse() }, func(v any) any { return v }}
}

// Typed is Generated for a parse that returns a view, whose plain value materialize makes.
func Typed[V, P any](t *testing.T, d interface{ Edit(int, int, string) error }, err error, parse func(...runtime.ParseOption) (V, error), materialize func(V) P) Document {
	t.Helper()
	doc := Generated(t, d, err, parse)
	doc.Plain = func(v any) any { return materialize(v.(V)) }
	return doc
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
	want, err := json.Marshal(d.Plain(first))
	if err != nil {
		t.Fatal(err)
	}
	// The reader gives no sign to the parses, so that the race detector sees no order between the two.
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 20 {
			if got, err := json.Marshal(d.Plain(first)); err != nil || string(got) != string(want) {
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
		got, _ := json.Marshal(d.Plain(v))
		want, _ := json.Marshal(d.Plain(s))
		if string(got) != string(want) || errs != wantErrs {
			t.Errorf("route %d, edit %d: tree\n%s\n%s\nfrom scratch\n%s\n%s", route, i, got, errs, want, wantErrs)
		}
		if len(got) < 10 {
			t.Fatalf("route %d, edit %d: no tree: %s, %s", route, i, got, errs)
		}
		// The view that ParseValue returns holds the node of the result.
		walker := walker{t: t, seen: map[seen]bool{}}
		walker.walk(reflect.ValueOf(v), "result")
		if walker.nodes == 0 {
			t.Fatalf("route %d, edit %d: found no node in the result", route, i)
		}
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
