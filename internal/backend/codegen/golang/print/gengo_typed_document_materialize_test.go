package print_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/viewcheck"
)

// TestGeneratedTypedDocumentMaterialize checks MaterializeValue and Materialize on the views of a
// typed Document: they return the value of ParseValue outside a Document with its identities and
// aliases, a fresh value on each call that shares nothing with the Document or the views, and the
// views of types named like the names of the parser package compile next to them.
func TestGeneratedTypedDocumentMaterialize(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds a standalone generated parser")
	}
	g, err := parseTest(`type Token = { Text string }
type Document = { Text string }
type ParseStats = { Text string }
type Span = { Text string }
type Link = { Label *string; Next *Link }
type Alt ~ Token | Link
type Box = { First Token; Again Token; Items []Token; AgainItems []Token; Optional []*Token; Nested [][]Token; Empty []Token; NilList []Token; Choice Alt; Link *Link }
rule main = x:token => Box{First: $x, Again: $x, Items: []Token{$x, $x}, Optional: []*Token{nil, $x}, Nested: [][]Token{[]Token{$x}}, Choice: $x}
rule token Token = t:("x") #atomic => Token{Text: text($t)}`)
	if err != nil {
		t.Fatal(err)
	}
	// The types are named like the names of the parser package (Document, ParseStats, Span) and live
	// in their own package, so that they compile next to them; their views live in the parser package.
	dir := t.TempDir()
	codegentest.GeneratePackage(t, dir, "doc", g, common.GenOptions{Start: "main", Types: true, Document: true})
	ordinary := codegentest.GeneratePackage(t, dir, "ordinary", g, common.GenOptions{Start: "main", Types: true})
	if strings.Contains(ordinary, "MaterializeValue") || strings.Contains(ordinary, "type BoxView") {
		t.Fatalf("generation without Documents includes views")
	}
	for name, text := range map[string]string{
		"go.mod": codegentest.GoMod("codegentest"),
		"doc/parser_test.go": `package doc
import (
 "codegentest/doc/types"
 "reflect"
 "testing"
 sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)
// aliases fails where b lacks the identities that ParseValue gives the action's values.
func aliases(t *testing.T, what string, b *types.Box) {
 t.Helper()
 if b.First!=b.Again || b.Items[0]!=b.First || b.Items[1]!=b.First || b.Optional[0]!=nil || b.Optional[1]!=b.First || b.Nested[0][0]!=b.First || b.Choice.(*types.Token)!=b.First {t.Fatalf("%s: typed identity changed",what)}
 if b.Empty!=nil || b.NilList!=nil || b.Link!=nil {t.Fatalf("%s: absent values changed",what)}
}
func TestMaterializeOwnershipAndAliases(t *testing.T) {
 d,err:=NewDocument("x");if err!=nil {t.Fatal(err)}
 v,err:=d.ParseValue();if err!=nil {t.Fatal(err)}
 want,err:=ParseValue("x");if err!=nil {t.Fatal(err)}
 aliases(t,"ParseValue",want)
 m,m2:=MaterializeValue(v),MaterializeValue(v)
 if !reflect.DeepEqual(m,want) || !reflect.DeepEqual(v.Materialize(),want) {t.Fatalf("MaterializeValue %#v, want %#v",m,want)}
 aliases(t,"MaterializeValue",m)
 if m==m2 || m.First==m2.First {t.Fatal("MaterializeValue returned shared values")}
 // The views of one value are equal, as the plain values are one value.
 if v.First()!=v.Again() || v.Items().At(0)!=v.First() || v.Nested().At(0).At(0)!=v.First() {t.Fatal("the views of one value differ")}
 if c,ok:=v.Choice().Token();!ok || c!=v.First() {t.Fatal("the member view differs from the field's view")}
 if v.Link().IsValid() || v.Empty().IsValid() || v.Optional().At(0).IsValid() {t.Fatal("absent values have valid views")}
 m.First.Text="public"
 if v.First().Text()!="x" || m2.First.Text!="x" || v.First().Materialize().Text!="x" {t.Fatal("mutating a materialized value reached the Document")}
 again,err:=d.ParseValue();if err!=nil {t.Fatal(err)}
 if again.First().Text()!="x" {t.Fatal("mutating a materialized value changed a later result")}
}
func TestViewsOfCollidingNames(t *testing.T) {
 var n sxirvalue.Node
 if DocumentViewOf(n).IsValid() || ParseStatsViewOf(n).IsValid() || SpanViewOf(n).IsValid() || DocumentViewOf(n).Materialize()!=nil {t.Fatal("the zero Node has a valid view")}
}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("typed Document materialization: %v\n%s", err, output)
	}
}

// TestGeneratedTypedDocumentMaterializeEqualsParseValue compares MaterializeValue and the view of a Document
// with ParseValue in full where the fields of one result differ in how they hold a value: one node held by its
// type, as node[_] and as a value without a static type, in either order and also nested deeper than the
// converter goes on the stack; optional scalars, lists and tuples behind aliases; and types whose names look
// like those of views.
func TestGeneratedTypedDocumentMaterializeEqualsParseValue(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds standalone generated parsers")
	}
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoMod("codegentest"))
	write("viewcheck/viewcheck.go", viewcheck.Source("viewcheck"))
	for _, c := range []struct{ name, src, texts, more string }{
		{"general", `type R = { A node[_]; B node[string]; C _; D node[_]; E node[string]; Next *R }
rule main R = t:"a" n:main? => R{A: $t, B: $t, C: $t, D: $t, E: $t, Next: $n}`, heldTexts, heldAliases},
		{"specific", `type R = { B node[string]; A node[_]; E node[string]; D node[_]; C _; Next *R }
rule main R = t:"a" n:main? => R{B: $t, A: $t, E: $t, D: $t, C: $t, Next: $n}`, heldTexts, heldAliases},
		{"sequences", `type R = { A node[_]; B node[[]node[string]]; C _; D node[_] }
rule main R = t:"a"* $$ => R{A: $t, B: $t, C: $t, D: $t}`, `"", "a", "aaa"`, ""},
		{"named", `type N = node[string]
type L = node[[]node[string]]
type R = { N N; N2 N; A node[_]; D node[_]; B node[string]; E node[string]; L L; L2 L; LA node[_]; LD node[_]; LB node[[]node[string]]; LE node[[]node[string]]; U node[[]node[string]]; V node[[]node[string]]; Next *R }
rule name N = "a"
rule names L = "b"*
rule main R = t:name l:names u:"c"* n:main? => R{N: $t, N2: $t, A: $t, D: $t, B: $t, E: $t, L: $l, L2: $l, LA: $l, LD: $l, LB: $l, LE: $l, U: $u, V: $u, Next: $n}`,
			`"a", "abbc", strings.Repeat("abcc", 300)`, namedAliases},
		{"aliases", `type M ~ *int
type S ~ *string
type L ~ []int
type P ~ (int, string)
type R = { A M; B S; C L; D *P; E []*int; F []P; G *int; H M }
rule main R = "a" $$ => R{A: 1, C: []int{1,2}, D: (1, "x"), E: []*int{nil, 3}, F: []P{(2, "y")}, G: 0}`, `"a", "b"`, ""},
		{"names", `type Item = { X string }
type ItemView = { X Item }
type Error1 = { X string }
type Scalar = { X string }
type J ~ Item | ItemView | Node
type Node = { Kind J; Value string; N int }
rule main Node = "a" $$ => Node{Kind: ItemView{X: Item{X: "q"}}, Value: "v", N: 3}`, `"a", "b"`, ""},
	} {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		codegentest.GeneratePackage(t, dir, c.name, g, common.GenOptions{Start: "main", Types: true, Document: true})
		write(c.name+"/parser_test.go", strings.NewReplacer("PACKAGE", c.name, "TEXTS", c.texts).Replace(materializeEqualsParseValue)+c.more)
	}
	cmd := childexec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("MaterializeValue against ParseValue: %v\n%s", err, output)
	}
}

const heldTexts = `"a", "aa", strings.Repeat("a", 255), strings.Repeat("a", 256), strings.Repeat("a", 257), strings.Repeat("a", 600)`

// heldAliases checks that the fields that hold one node in one Go type hold one value.
const heldAliases = `
func TestAliasesByType(t *testing.T) {
 d, err := NewDocument(strings.Repeat("a", 600))
 if err != nil { t.Fatal(err) }
 v, err := d.ParseValue()
 if err != nil { t.Fatal(err) }
 n := 0
 for r := MaterializeValue(v); r != nil; r = r.Next {
  if r.A != r.D || r.B != r.E || r.C != any(r.B) || r.A.Value != "a" || r.B.Value != "a" { t.Fatalf("level %d: %p %p, %p %p %p", n, r.A, r.D, r.B, r.E, r.C) }
  n++
 }
 if n != 600 { t.Fatalf("%d levels", n) }
}
`

// namedAliases checks the same of nodes of named types, which a field holds by the name, by the type that the
// name stands for or as node[_], and of nodes of lists.
const namedAliases = `
func TestAliasesOfNamedNodes(t *testing.T) {
 d, err := NewDocument(strings.Repeat("abcc", 300))
 if err != nil { t.Fatal(err) }
 v, err := d.ParseValue()
 if err != nil { t.Fatal(err) }
 n := 0
 for r := MaterializeValue(v); r != nil; r = r.Next {
  for name, same := range map[string]bool{
   "N": r.N != nil && r.N == r.N2, "node[_] of N": r.A != nil && r.A == r.D, "node[string] of N": r.B != nil && r.B == r.E,
   "L": r.L != nil && r.L == r.L2, "node[_] of L": r.LA != nil && r.LA == r.LD, "a list node of L": r.LB != nil && r.LB == r.LE,
   "a list node": r.U != nil && r.U == r.V,
  } {
   if !same { t.Errorf("level %d: two fields that hold %s hold two values", n, name) }
  }
  if t.Failed() { return }
  n++
 }
 if n != 300 { t.Fatalf("%d levels", n) }
}
`

const materializeEqualsParseValue = `package PACKAGE
import (
 "codegentest/viewcheck"
 "fmt"
 "reflect"
 "strings"
 "testing"
)
var _ = strings.Repeat
func TestEqualsParseValue(t *testing.T) {
 for _, text := range []string{TEXTS} {
  want, wantErr := ParseValue(text)
  d, err := NewDocument(text)
  if err != nil { t.Fatal(err) }
  v, err := d.ParseValue()
  if fmt.Sprint(err) != fmt.Sprint(wantErr) { t.Errorf("%.9q: error %v, want %v", text, err, wantErr) }
  if m := MaterializeValue(v); !reflect.DeepEqual(m, want) { t.Errorf("%.9q (%d bytes): MaterializeValue %#v, want %#v", text, len(text), m, want) }
  if err := viewcheck.Check(v, want); err != nil { t.Errorf("%.9q (%d bytes): %v", text, len(text), err) }
 }
}
`

// TestGeneratedTypedDocumentMaterializeDeep checks MaterializeValue on values nested deep, on a stack too
// small for a conversion that recurses over them. A right-recursive value reaches the default nesting limit
// and, with the limit raised, passes it. A left-recursive one nests with the length of the text whatever the
// limit. Each way in which a value contains others without a bound has a case: structs, nodes of a
// recursive named type and values without a static type.
func TestGeneratedTypedDocumentMaterializeDeep(t *testing.T) {
	t.Parallel()
	runDocumentBudgetFixtureWith(t, common.GenOptions{Package: "fixture", Start: "main", Types: true, Document: true}, `type Num = { Text string }
type Sum = { Left Expr; Right *Num }
type Expr ~ Num | Sum
type Link = { Label string; Next *Link }
type Tree = node[[]Tree]
type Root = { Sum *Expr; Link *Link; Tree *Tree; Any _ }
rule main Root = rsum / rlink / rtree / rany
rule rsum Root = "s" s:sum $$ => Root{Sum: $s}
rule rlink Root = "l" l:link $$ => Root{Link: $l}
rule rtree Root = "t" t:tree $$ => Root{Tree: $t}
rule rany Root = "a" a:any $$ => Root{Any: $a}
rule sum Expr = add / num
rule add Sum = l:sum "+" r:num => Sum{Left: $l, Right: $r}
rule num Num = t:[0-9] => Num{Text: text($t)}
rule link Link = "(" n:link? ")" => Link{Label: "x", Next: $n}
rule tree Tree = "[" t:tree* "]" => Tree{$t}
rule any = "<" any* ">"`, fixtureMaterializeDeep)
}

const fixtureMaterializeDeep = `package fixture
import (
  "reflect"
  "runtime/debug"
  "strings"
  "testing"
)
func nested(n int, open, close string) string { return strings.Repeat(open, n) + strings.Repeat(close, n) }
func view(t *testing.T, text string, opts ...ParseOption) RootView {
  t.Helper()
  d, err := NewDocument(text)
  if err != nil { t.Fatal(err) }
  v, err := d.ParseValue(opts...)
  if err != nil { t.Fatal(err) }
  return v
}
// small materializes v on a stack of 1 MiB, which 100,000 nested calls do not fit.
func small(v RootView) *Root {
  done := make(chan *Root)
  defer debug.SetMaxStack(debug.SetMaxStack(1 << 20))
  go func() { done <- MaterializeValue(v) }()
  return <-done
}
func linkDepth(l *Link) (n int) {
  for ; l != nil; l = l.Next {
    if l.Label != "x" { return -1 }
    n++
  }
  return n
}
func anyDepth(x any) (n int) {
  for {
    node, ok := x.(*TNode[any])
    if !ok { return n }
    kids, _ := node.Value.([]any)
    if len(kids) == 0 { return n }
    if len(kids) == 3 { x = kids[1]; n++ } else { x = kids[0] }
  }
}
const limit = 100000 // the default nesting limit
func TestMaterializeAtTheNestingLimit(t *testing.T) {
  // The deepest text that the default limit accepts, and one level more.
  deepest := limit
  accepts := func(n int) bool { _, err := ParseValue("l" + nested(n, "(", ")")); return err == nil }
  for !accepts(deepest) && deepest > limit-4 { deepest-- }
  if !accepts(deepest) || accepts(deepest+1) { t.Fatalf("no deepest text near the limit %d", limit) }
  if n := linkDepth(small(view(t, "l"+nested(deepest, "(", ")"))).Link); n != deepest { t.Errorf("depth %d, want %d", n, deepest) }
}
func TestMaterializeBeyondTheNestingLimit(t *testing.T) {
  const n = 3 * limit
  if d := linkDepth(small(view(t, "l"+nested(n, "(", ")"), WithLimits(Limits{Depth: 2 * n}))).Link); d != n { t.Errorf("raised limit: depth %d, want %d", d, n) }
  // A left-recursive rule nests its value without nesting calls, so the default limit accepts it.
  sum := small(view(t, "s1"+strings.Repeat("+2", n))).Sum
  d := 0
  for {
    s, ok := sum.(*Sum)
    if !ok { break }
    if s.Right.Text != "2" || int(s.End) != 2+2*(n-d) { t.Fatalf("operand at depth %d: %q, end %d", d, s.Right.Text, s.End) }
    sum = s.Left
    d++
  }
  if num, ok := sum.(*Num); d != n || !ok || num.Text != "1" { t.Errorf("left recursion: depth %d of %d, first operand %v", d, n, sum) }
}
func TestMaterializeDeepNodes(t *testing.T) {
  const n = limit / 2
  tree, d := small(view(t, "t"+nested(n, "[", "]"))).Tree, 1
  for ; len(tree.Value) > 0; d++ { tree = tree.Value[0] }
  if d != n { t.Errorf("named node type: depth %d, want %d", d, n) }
  if d := anyDepth(small(view(t, "a"+nested(n, "<", ">"))).Any); d != n { t.Errorf("value without a static type: depth %d, want %d", d, n) }
}
// Where the converter starts again from a shallow stack, in the middle of lists and beside other values, the
// value is still the one of ParseValue.
func TestMaterializeMatchesParseValueAcrossDepths(t *testing.T) {
  wide := func(open, close string, n int) string {
    text := ""
    for i := 0; i < n; i++ { text = open + open + close + text + open + close + close }
    return text
  }
  for _, n := range []int{1, 100, 255, 256, 257, 258, 600} {
    for _, text := range []string{"s1" + strings.Repeat("+2", n), "l" + nested(n, "(", ")"), "t" + wide("[", "]", n), "a" + wide("<", ">", n)} {
      want, err := ParseValue(text)
      if err != nil { t.Fatal(err) }
      if got := MaterializeValue(view(t, text)); !reflect.DeepEqual(got, want) { t.Errorf("%c nested %d: the materialized value differs from the one of ParseValue", text[0], n) }
    }
  }
}
`
