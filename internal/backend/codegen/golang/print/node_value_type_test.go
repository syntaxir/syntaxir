package print_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// nodeValueGrammar has nodes whose value is an optional tuple, an optional list or a join of tuples that share a Go
// type, of named types that nest and of types without a name.
const nodeValueGrammar = `type Opt = node[*(*Opt, node[string])]
type Chain = node[*[]Chain]
type Joined = node[(*Joined, node[string]) | (Joined, node[string])]
type All = { O Opt; C Chain; J Joined; P node[*(node[string], node[string])]; L node[*[]node[string]]; K node[(node[string], node[string]) | (node[string], *node[string])] }
rule main All = o:opts "," c:chains "," j:joins "," p:pair l:[x-z]* ";" $$ => All{O: $o, C: $c, J: $j, P: $p, L: $l, K: $p}
rule pair = "a" "b"
rule opts Opt = opts? "+"
rule chains Chain = more+ / first+
rule more Chain = v:chains "+" => $v
rule first Chain = "." v:nothing => $v
rule nothing Chain = never*
rule never Chain = "!" v:chains => $v
rule joins Joined = joins "+" / joins? "."
`

const nodeValueTest = `package views
import (
 "fmt"
 "strings"
 "testing"
)
func plainChain(c *Chain) string {
 var b strings.Builder
 fmt.Fprint(&b, "[", c.Start, " ", c.End)
 for _, x := range c.Value { b.WriteString(plainChain(x)) }
 return b.String() + "]"
}
func viewChain(c ChainView) string {
 var b strings.Builder
 fmt.Fprint(&b, "[", c.Start(), " ", c.End())
 for _, x := range c.Value().All() { b.WriteString(viewChain(x)) }
 return b.String() + "]"
}
func plain(v *All) (out []string) {
 add := func(xs ...any) { out = append(out, fmt.Sprintln(xs...)) }
 for x := v.O; x != nil; x = x.Value.E0 { add("opt", x.Start, x.End, x.Value.E1.Value, x.Value.E1.Start) }
 for x := v.J; x != nil; x = x.Value.E0 { add("joined", x.Start, x.End, x.Value.E1.Value, x.Value.E1.Start) }
 add("chain", plainChain(v.C))
 add("pair", v.P.Start, v.P.Value.E0.Value, v.P.Value.E1.Value, v.K.End, v.K.Value.E0.Value, v.K.Value.E1.Value)
 for i, x := range v.L.Value { add("list", i, x.Value, x.Start) }
 return out
}
func view(v AllView) (out []string) {
 add := func(xs ...any) { out = append(out, fmt.Sprintln(xs...)) }
 for x := v.O(); x.IsValid(); x = x.Value().E0() { add("opt", x.Start(), x.End(), x.Value().E1().Value(), x.Value().E1().Start()) }
 for x := v.J(); x.IsValid(); x = x.Value().E0() { add("joined", x.Start(), x.End(), x.Value().E1().Value(), x.Value().E1().Start()) }
 add("chain", viewChain(v.C()))
 p, k := v.P().Value(), v.K().Value()
 add("pair", v.P().Start(), p.E0().Value(), p.E1().Value(), v.K().End(), k.E0().Value(), k.E1().Value())
 for i, x := range v.L().Value().All() { add("list", i, x.Value(), x.Start()) }
 return out
}
func TestViewsReadTheValues(t *testing.T) {
 for _, c := range []struct{ text string; lines int }{{"+,.,.,ab;", 4}, {"+++,.++,.++,abxyz;", 11}} {
  want, err := ParseValue(c.text)
  if err != nil { t.Fatal(err) }
  d, err := NewDocument(c.text)
  if err != nil { t.Fatal(err) }
  got, err := d.ParseValue()
  if err != nil { t.Fatal(err) }
  w := fmt.Sprint(plain(want))
  if n := len(plain(want)); n != c.lines { t.Errorf("%s: %d values, want %d: %s", c.text, n, c.lines, w) }
  if g := fmt.Sprint(view(got)); g != w { t.Errorf("%s: the views read\n%s, want\n%s", c.text, g, w) }
  if g := fmt.Sprint(plain(MaterializeValue(got))); g != w { t.Errorf("%s: materialized\n%s, want\n%s", c.text, g, w) }
 }
}
`

// castGrammar has rules without a declared type whose value is a node of such a type, by a cast: the result of the
// parse, and the elements of a list.
const castGrammar = `@start(default)
rule main = x:pair $$ => $x.(node[*(node[string], node[string])])
rule pair = "a" "b"
@start
rule list = xs:item* $$ => $xs
rule item = x:pair => $x.(node[*(node[string], node[string])])
@start
rule joined = xs:either* $$ => $xs
rule either = x:pair => $x.(node[(node[string], node[string]) | (node[string], *node[string])])
`

const castTest = `package PACKAGE
import "testing"
func TestCasts(t *testing.T) {
 v, err := ParseValue("ab")
 if err != nil { t.Fatal(err) }
 if v.Value == nil || v.Value.E0.Value+v.Value.E1.Value != "ab" { t.Errorf("result %+v", v.Value) }
 l, err := ParseRuleValue("list", "abab")
 if err != nil { t.Fatal(err) }
 items := l.(*TNode[[]*TNode[*Tuple2[*TNode[string], *TNode[string]]]]).Value
 if len(items) != 2 || items[1].Value == nil || items[1].Value.E0.Value+items[1].Value.E1.Value != "ab" || items[1].Value.E1.Start != 3 { t.Errorf("list %+v", items) }
 l, err = ParseRuleValue("joined", "abab")
 if err != nil { t.Fatal(err) }
 joined := l.(*TNode[[]*TNode[Tuple2[*TNode[string], *TNode[string]]]]).Value
 if len(joined) != 2 || joined[1].Value.E0 == nil || joined[1].Value.E0.Value+joined[1].Value.E1.Value != "ab" { t.Errorf("joined %+v", joined) }
}
`

// joinGrammar has joins with unnamed node members whose value is an optional or joined tuple or list, and with ones
// that hold neither: an optional string, a string or a tuple, and an int, which no node holds. The type TupleNode has
// the name of a method.
const joinGrammar = `type Foo = { Name string }
type TupleNode = { Name string }
type Optional ~ Foo | node[*(node[string], node[string])] | node[*[]node[string]] | node[int] | node[*string]
type Joined ~ Foo | TupleNode | node[(node[string], node[string]) | (node[string], *node[string])] | node[[]node[string] | []*node[string]]
type Mixed ~ Foo | node[string | (node[string], node[string])] | node[int]
type All = { O node[[]Optional]; J node[[]Joined]; M node[[]Mixed] }
rule main All = o:optional* ";" j:joined* ";" m:mixed* $$ => All{O: $o, J: $j, M: $m}
rule optional Optional = foo / pair / list / word
rule joined Joined = foo / named / pair / list
rule mixed Mixed = foo / pair / word
rule foo = "f" => Foo{Name: "foo"}
rule named = "t" => TupleNode{Name: "named"}
rule pair = "a" "b"
rule list = [x-z]+
rule word = "w"
`

const joinTest = `package joins
import (
 "fmt"
 "reflect"
 "testing"
)
func pair(n TNodeOfView[Tuple2View[TNodeView, TNodeView]]) string { return n.Value().E0().Value() + n.Value().E1().Value() }
func list(n TNodeOfView[ListView[TNodeView]]) (s string) {
 for _, x := range n.Value().All() { s += x.Value() }
 return s
}
func TestJoins(t *testing.T) {
 d, err := NewDocument("fabxyw;ftabxy;fabw")
 if err != nil { t.Fatal(err) }
 v, err := d.ParseValue()
 if err != nil { t.Fatal(err) }
 var got []string
 add := func(member, text string) { got = append(got, member+" "+text) }
 for _, x := range v.O().Value().All() {
  if m, ok := x.Foo(); ok { add("Foo", m.Name()) }
  if m, ok := x.TupleNode(); ok { add("TupleNode", pair(m)) }
  if m, ok := x.ListNode(); ok { add("ListNode", list(m)) }
  if _, ok := x.OtherNode(); ok { t.Error("a node of an int") }
  if m, ok := x.OtherNode_(); ok { add("OtherNode_", fmt.Sprint(m.Value())) }
 }
 for _, x := range v.J().Value().All() {
  if m, ok := x.Foo(); ok { add("Foo", m.Name()) }
  if m, ok := x.TupleNode(); ok { add("TupleNode", m.Name()) }
  if m, ok := x.TupleNode_(); ok { add("TupleNode_", pair(m)) }
  if m, ok := x.ListNode(); ok { add("ListNode", list(m)) }
 }
 for _, x := range v.M().Value().All() {
  if m, ok := x.Foo(); ok { add("Foo", m.Name()) }
  if m, ok := x.OtherNode(); ok { add("OtherNode", fmt.Sprint(m.Type())) }
  if _, ok := x.OtherNode_(); ok { t.Error("a node of an int") }
 }
 want := "[Foo foo TupleNode ab ListNode xy OtherNode_ w Foo foo TupleNode named TupleNode_ ab ListNode xy Foo foo OtherNode tuple OtherNode string]"
 if fmt.Sprint(got) != want { t.Errorf("members %v, want %s", got, want) }
 plain, err := ParseValue("fabxyw;ftabxy;fabw")
 if err != nil { t.Fatal(err) }
 if m := MaterializeValue(v); !reflect.DeepEqual(m, plain) { t.Errorf("materialized %+v, want %+v", m, plain) }
}
`

// TestGeneratedNodeValueTypes checks the nodes whose value is an optional or joined tuple or list: the views of a
// Document read one after another what ParseValue returns, the methods of a join are named by what its members hold,
// and a parser takes them as the value of a rule without a
// declared type, whether it is told to convert from nodes or chooses this itself.
func TestGeneratedNodeValueTypes(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	if testing.Short() {
		t.Skip("builds standalone generated parsers")
	}
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoMod("codegentest"))
	for _, c := range []struct {
		name, grammar, test string
		opts                common.GenOptions
	}{
		{"views", nodeValueGrammar, nodeValueTest, common.GenOptions{Document: true}},
		{"joins", joinGrammar, joinTest, common.GenOptions{Document: true}},
		{"casts", castGrammar, castTest, common.GenOptions{}},
		{"castsconverted", castGrammar, castTest, common.GenOptions{NoOpt: codegentest.ConvertIf(true)}},
	} {
		g, err := parseTest(c.grammar)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		c.opts.Package, c.opts.Start, c.opts.Types = c.name, "main", true
		code, err := codegentest.GenerateCode(t, g, c.opts)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !strings.Contains(string(code), "type astConv") {
			t.Errorf("%s: the parser does not convert from nodes", c.name)
		}
		write(c.name+"/parser.go", string(code))
		write(c.name+"/parser_test.go", strings.Replace(c.test, "PACKAGE", c.name, 1))
	}
	if out, err := runDeepConversion(dir, "./..."); err != nil {
		t.Fatalf("values of nodes: %v\n%s", err, out)
	}
}
