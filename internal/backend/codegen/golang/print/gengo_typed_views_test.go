package print_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestTypedViewNameCollisions checks that a parser with types and Documents rejects the types whose
// views would have the name of a view type that the parser package declares for the library's
// types, with a message that names the type and what it collides with, and that a parser without
// Documents, which declares no views, accepts them.
func TestTypedViewNameCollisions(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	// No type is named List, whose view would be the library's ListView: the name is reserved.
	list, err := parseTest(`type List = { X string }
rule main = t:"a" => List{X: text($t)}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := codegentest.GenerateCode(t, list, common.GenOptions{Package: "p", Start: "main", Types: true, Document: true}); err == nil || !strings.Contains(err.Error(), "type List is reserved") {
		t.Errorf("List: error %v, want the reserved name", err)
	}
	g, err := parseTest(`type TNodeOf = { X string }
rule main TNodeOf = t:"a" => TNodeOf{X: text($t)}`)
	if err != nil {
		t.Fatal(err)
	}
	const want = "the type TNodeOf has a view named TNodeOfView, which is the name of the view type that a parser with Documents declares for the views of nodes of tuple and list values (TNodeOfView); rename the type"
	if _, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Start: "main", Types: true, Document: true}); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("TNodeOf: error %v, want %q", err, want)
	}
	if _, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Start: "main", Types: true}); err != nil {
		t.Errorf("TNodeOf without Documents: %v", err)
	}
}

// TestTypedViewConstructorsKeepApart builds a parser with Documents whose types are named like the
// constructors of other views would be under a New prefix (NewItem beside Item, NewError, NewList,
// ...): the constructors are named <Type>ViewOf, so no view takes the name of a constructor and the
// parser builds.
func TestTypedViewConstructorsKeepApart(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	g, err := parseTest(`type Item = { X string }
type NewItem = { I Item }
type NewError = { X string }
type NewTNode = { X string }
type NewList = { X string }
type NewTNodeOf = { X node[(node[string], node[string])] }
type NewTuple2 = { X (string, int) }
type ItemViewOf = { X string }
type All = { A NewItem; B NewError; C NewTNode; D NewList; E NewTNodeOf; F NewTuple2; G ItemViewOf }
rule main All = i:item p:([a-z] [a-z]) => All{A: NewItem{I: $i}, B: NewError{X: "b"}, C: NewTNode{X: "c"}, D: NewList{X: "d"}, E: NewTNodeOf{X: $p}, F: NewTuple2{X: ("f", 1)}, G: ItemViewOf{X: "g"}}
rule item Item = t:"a" => Item{X: text($t)}`)
	if err != nil {
		t.Fatal(err)
	}
	const module = "example.com/viewsapart"
	files, err := codegentest.Generate(t, g, common.GenOptions{Module: module, Package: "apart", Start: "main", Lib: common.LibImport, Types: true, Document: true})
	if err != nil {
		t.Fatal(err)
	}
	src := string(codegentest.MergeGenerated(files))
	for _, name := range []string{"func ItemViewOf(", "func NewItemViewOf(", "func ItemViewOfViewOf(", "func ListViewOf[", "func TNodeOfViewOf["} {
		if !strings.Contains(src, name) {
			t.Errorf("no %s in the generated parser", name)
		}
	}
	if testing.Short() {
		return
	}
	dir := t.TempDir()
	codegentest.WriteGenerated(t, dir, module, files)
	codegentest.GoVetAndTest(t, dir, false)
}

// TestTypedViewsOwnNamesAndAllocations builds a typed Document of a grammar whose struct has fields
// named like the methods of every view (IsValid, Node, Materialize), which the view reads with
// methods of a "_" suffix, and checks that reading the views of a result, also one whose values an
// edit before them shifted, allocates nothing.
func TestTypedViewsOwnNamesAndAllocations(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds a standalone generated parser")
	}
	g, err := parseTest(`type Item = { Name string; N int; Ok bool; Key node[string] }
type Own = { IsValid string; Node string; Materialize string; Items []Item; Pairs [](Item, int) }
@start
rule main Own = xs:item* ";" ps:pair* $$ => Own{IsValid: "v", Node: "n", Materialize: "m", Items: $xs.Value, Pairs: $ps.Value}
rule item Item = t:[a-z]+ #atomic " "* => Item{Name: text($t), N: len($t), Ok: true, Key: $t}
rule pair (Item, int) = i:item "=" d:[0-9]+ #atomic " "* => ($i, len($d))`)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	codegentest.GeneratePackageIn(t, dir, "typedviews", "views", g, common.GenOptions{Start: "main", Types: true, Document: true})
	for name, text := range map[string]string{
		"go.mod": codegentest.GoMod("typedviews"),
		"views/views_test.go": `package views
import (
 "reflect"
 "strings"
 "testing"
)
var sink int
// walk reads every value of the view.
func walk(v OwnView) {
 sink += len(v.IsValid_()) + len(v.Node_()) + len(v.Materialize_()) + v.Start() + v.End()
 for i, it := range v.Items().All() {
  sink += i + len(it.Name()) + it.N() + it.Start() + it.End() + it.Key().Start() + len(it.Key().Value())
  if it.Ok() { sink++ }
 }
 ps := v.Pairs()
 for i := range ps.Len() {
  p := ps.At(i)
  sink += len(p.E0().Name()) + p.E1() + int(p.E0().Span().End)
 }
}
func TestOwnNames(t *testing.T) {
 d, err := NewDocument("ab c;x=12 yz=3")
 if err != nil { t.Fatal(err) }
 v, err := d.ParseValue()
 if err != nil { t.Fatal(err) }
 if v.IsValid_() != "v" || v.Node_() != "n" || v.Materialize_() != "m" || !v.IsValid() || !v.Node().IsValid() {
  t.Fatalf("own names: %q %q %q", v.IsValid_(), v.Node_(), v.Materialize_())
 }
 want, _ := ParseValue(d.Text())
 if m := v.Materialize(); !reflect.DeepEqual(m, want) || m.IsValid != "v" { t.Fatalf("Materialize %#v, want %#v", m, want) }
}
func TestReadsDoNotAllocate(t *testing.T) {
 text := strings.Repeat("ab c ", 40) + ";" + strings.Repeat("x=12 yz=3 ", 40)
 d, err := NewDocument(text)
 if err != nil { t.Fatal(err) }
 first, err := d.ParseValue()
 if err != nil { t.Fatal(err) }
 // An insertion before every value shifts the values that the next parse reuses.
 if err := d.Edit(0, 0, "zz "); err != nil { t.Fatal(err) }
 shifted, err := d.ParseValue()
 if err != nil || d.Stats().Reused == 0 { t.Fatalf("reparse: %v, stats %+v", err, d.Stats()) }
 if shifted.Items().At(1).Start() != first.Items().At(0).Start()+3 { t.Fatal("the reused item did not shift") }
 for name, v := range map[string]OwnView{"first": first, "shifted": shifted} {
  walk(v)
  if n := testing.AllocsPerRun(20, func() { walk(v) }); n != 0 { t.Errorf("%s: %v allocations per walk", name, n) }
 }
}
`,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("typed views: %v\n%s", err, out)
	}
}
