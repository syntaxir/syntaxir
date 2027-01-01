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

// spanlessCases are grammars that the contract of spanless-values is tested with: no range is read (the
// parser's string cells hold none), one is (the cells keep it), a tuple node's range is read, and a
// string node's width is.
var spanlessCases = []struct {
	name, grammar string
	inputs        []string
	cells         string // the string cells of the spanless parser: "V" (none keeps a range), "full", "mixed", or "none" (the parser builds no cell: a read of a field of a node type runs the Node conversion)
}{
	{"plain", `type Token = { Text string }
type Doc = { Tokens []Token }
@start
rule main Doc = ws xs:token* => Doc{Tokens: $xs.Value}
rule token Token = t:[a-z]+ #atomic ws => Token{Text: text($t)}
rule ws = " "*`, []string{"", "ab cd e", " x", "a1", "ab  cd  ef  gh"}, "V"},
	{"width", `type Token = { Text string; Width int }
type Doc = { Tokens []Token }
@start
rule main Doc = ws xs:token* => Doc{Tokens: $xs.Value}
rule token Token = t:[a-zé]+ #atomic ws => Token{Text: text($t), Width: len($t)}
rule ws = " "*`, []string{"", "ab cé e", "éé"}, "V"},
	{"demand", `type Token = { Text string; Pos int }
type Doc = { Tokens []Token }
@start
rule main Doc = ws xs:token* => Doc{Tokens: $xs.Value}
rule token Token = t:[a-zé]+ #atomic ws => Token{Text: text($t), Pos: $t.Start}
rule ws = " "*`, []string{"", "ab cé e", " éé", "a1"}, "full"},
	{"tuple", `type Pair = { Left string; At int }
@start
rule main Pair = ws p:(a:[a-z]+ ws b:[a-z]+) => Pair{Left: text($a), At: $p.Start}
rule ws = " "*`, []string{"ab cd", " x y", "x"}, "full"},
	// A node that an action reads back from the field of a value that the parse made has the range it had (a read of
	// a field of a node type is one the typed library does not mirror, so the parser converts the Node tree).
	{"back", `type Word = { W node[string]; P node[_] }
type Out = { At int; End int; Text string; PT string; PA int }
@start
rule main Out = ws w:word => Out{At: $w.W.Start, End: $w.W.End, Text: text($w.W), PT: text($w.P), PA: $w.P.Start}
rule word Word = p:(a:name " "+ b:name) "!" => Word{W: $a, P: $p}
rule name node[string] = t:[a-zé]+ #atomic => $t
rule ws = " "*`, []string{" éa  bc!", "a b!", "a b", "ab!"}, "none"},
	// One rule reads the range of its node and another builds nodes that only text reads: the cells are mixed.
	{"mixed", `type Item = { Key string; At int; Val string }
@start
rule main []Item = ws xs:item* => $xs.Value
rule item Item = k:key ws v:val ws => Item{Key: text($k), At: $k.Start, Val: $v}
rule key node[string] = t:[a-z]+ #atomic => $t
rule val string = t:[0-9]+ #atomic => text($t)
rule ws = " "*`, []string{"", "ab 12", " ab 1  cd 22 ", "ab"}, "mixed"},
	// A .Start read whose receiver is not known to be a node (the elements of a list of lists are any) still reads the
	// range of a node at run time: without the read the parser would keep no range (the cells would be "V").
	{"unknown", `type Out = { A int; T string }
@start
rule main Out = ws x:g => Out{A: $x[0].Start.(int), T: "u"}
rule g = ("(" x:g ")" => list(list($x[0]))) / (t:[a-z]+ #atomic => list($t))
rule ws = " "*`, []string{"", "a", "(a)", " ((ab))", "(", "ab!"}, "full"},
	// A struct with a field Start joined with a node: the access is typed on a join, so it is not a node-only member,
	// and reads the range of the node alternative.
	{"joinread", `type S = { Start int; Name string }
type Out = { A int }
@start
rule main Out = ws x:g => Out{A: $x.Start}
rule g S | node[string] = (t:[a-z]+ #atomic "!" => S{Start: 7, Name: text($t)}) / (t:[a-z]+ #atomic => $t)
rule ws = " "*`, []string{"", "a", "a!", " ab", "ab!c"}, "mixed"},
	// An access in a lambda body, typed once per type of its parameter.
	{"lambda", `type S = { Start int }
type Out = { As []int }
@start
rule main Out = ws xs:item* => Out{As: map($xs.Value, (e) => e.Start)}
rule item S | node[string] = (t:[a-z]+ #atomic "!" ws => S{Start: 7}) / (t:[a-z]+ #atomic ws => $t)
rule ws = " "*`, []string{"", "a", "a! b cd!", " x! y"}, "mixed"},
	// A cast of a list node or a tuple node has the range of the node, which the parse keeps while it runs; the
	// field that holds the node has none.
	{"castlist", `type Word = node[string]
type Out = { Items node[[]Word]; At int; To int; Text string }
@start
rule main Out = " "* xs:word+ => Out{Items: $xs, At: $xs.(node[[]Word]).Start, To: $xs.(node[[]Word]).End, Text: text($xs.(node[[]Word]))}
rule word Word = [a-zé] #atomic`, []string{"é", " abé", "   xyz", "a1", ""}, "full"},
	{"casttuple", `type Out = { Pair node[(node[string], node[string])]; At int; To int; Text string }
@start
rule main Out = " "* p:([a-zé] [0-9]) => Out{Pair: $p.(node[(node[string], node[string])]), At: $p.(node[(node[string], node[string])]).Start, To: $p.(node[(node[string], node[string])]).End, Text: text($p.(node[(node[string], node[string])]))}`, []string{"a1", " é2", "   b3", "a", ""}, "full"},
	// A cast without a reader of the range keeps none.
	{"castunread", `type Word = node[string]
type Out = { Items node[[]Word]; Pair node[(node[string], node[string])]; Count int }
@start
rule main Out = " "* xs:word* p:([0-9] [0-9]) => Out{Items: $xs.(node[[]Word]), Pair: $p.(node[(node[string], node[string])]), Count: len($xs.(node[[]Word]))}
rule word Word = [a-zé] #atomic`, []string{"12", "ab34", " é56", "a1", ""}, "V"},
	// An action that reads the range of a list node or a tuple node back from a field gets the range it had.
	{"backnodes", `type Word = node[string]
type In = { Items node[[]Word]; Pair node[(node[string], node[string])] }
type Out = { In In; At int; To int; Text string; PAt int; PTo int; PText string }
@start
rule main Out = " "* i:in => Out{In: $i, At: $i.Items.Start, To: $i.Items.End, Text: text($i.Items), PAt: $i.Pair.(node[(node[string], node[string])]).Start, PTo: $i.Pair.End, PText: text($i.Pair)}
rule in In = xs:word+ " "* p:([0-9] [0-9]) => In{Items: $xs, Pair: $p}
rule word Word = [a-zé] #atomic`, []string{"a12", " éb 34", "  abc  56", "a1", ""}, "none"},
	// An action that only moves such a field into a field of the same type reads no range of it, also where another
	// action reads the range of a node.
	{"movenodes", `type Word = node[string]
type In = { Items node[[]Word]; Pair node[(node[string], node[string])] }
type Out = { Items node[[]Word]; Pair node[(node[string], node[string])]; At int }
@start
rule main Out = " "* i:in e:"!" => Out{Items: $i.Items, Pair: $i.Pair, At: $e.Start}
rule in In = xs:word* p:([0-9] [0-9]) => In{Items: $xs, Pair: $p}
rule word Word = [a-zé] #atomic`, []string{"12!", " éb34!", "  abc56!", "a1!", "12"}, "full"},
	// The same two uses of the other fields that hold a list node or a tuple node: of a named node type, optional, in
	// another list, a tuple of no elements, and a member of a join.
	{"movekinds", `type Word = node[string]
type Words = node[[]Word]
type Tag = { Name string }
type Part ~ Tag | node[[]Word]
type In = { Named Words; Maybe *node[[]Word]; Rows node[[]node[[]Word]]; Unit node[()]; Part Part }
type Out = { Named Words; Maybe *node[[]Word]; Rows node[[]node[[]Word]]; Unit node[()]; Part Part; At int }
@start
rule main Out = " "* i:in e:"!" => Out{Named: $i.Named, Maybe: $i.Maybe, Rows: $i.Rows, Unit: $i.Unit, Part: $i.Part, At: $e.Start}
rule in In = n:words "," m:row? "," rs:line* "," u:unit "," p:part => In{Named: $n, Maybe: $m, Rows: $rs, Unit: $u, Part: $p}
rule words Words = word+
rule row node[[]Word] = word+
rule line node[[]Word] = r:row ";" => $r
rule unit node[()] = -"u"
rule part Part = row / tag
rule tag Tag = "#" t:[a-z]+ #atomic => Tag{Name: text($t)}
rule word Word = [a-zé] #atomic`, []string{"ab,c,d;ef;,u,xy!", " a,,,u,#t!", "  é,éb,é;,u,z!", "a,b,c,u,!", ""}, "mixed"},
	{"readkinds", `type Word = node[string]
type Words = node[[]Word]
type Tag = { Name string }
type Part ~ Tag | node[[]Word]
type In = { Named Words; Maybe *node[[]Word]; Rows node[[]node[[]Word]]; Unit node[()]; Part Part }
type Out = { In In; NAt int; NTo int; Maybe string; RAt int; RTo int; UAt int; Part int }
@start
rule main Out = " "* i:in "!" => Out{In: $i, NAt: $i.Named.Start, NTo: $i.Named.End, Maybe: text($i.Maybe), RAt: $i.Rows.Start, RTo: $i.Rows.End, UAt: $i.Unit.Start, Part: $i.Part.(node[[]Word]).Start}
rule in In = n:words "," m:row? "," rs:line* "," u:unit "," p:part => In{Named: $n, Maybe: $m, Rows: $rs, Unit: $u, Part: $p}
rule words Words = word+
rule row node[[]Word] = word+
rule line node[[]Word] = r:row ";" => $r
rule unit node[()] = -"u"
rule part Part = row / tag
rule tag Tag = "#" t:[a-z]+ #atomic => Tag{Name: text($t)}
rule word Word = [a-zé] #atomic`, []string{"ab,c,d;ef;,u,xy!", "  é,éb,é;,u,z!", " a,,,u,#t!", "a,b,c,u,!", ""}, "none"},
}

// A parser generated with spanless-values has no range on its structs and nodes, and returns the values
// of the parser generated without it with the ranges erased, for batch parses, parses that convert the Node
// tree and Documents under random edits; a parser that reads the range of a string node keeps it in its
// cells and still returns the value. The generated parser of both kinds shares the imported library.
func TestSpanlessValues(t *testing.T) {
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
	write("go.mod", codegentest.GoMod("spanlessvalues"))
	for i, c := range spanlessCases {
		g, err := parseTest(c.grammar)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		kinds := []struct {
			pkg  string
			opts common.GenOptions
		}{
			{"def", common.GenOptions{}},
			// Without typed-lowering, whose registers hold some of the string nodes that the cells of this form hold.
			{"span", common.GenOptions{Opt: map[string]int{"spanless-values": 1, "typed-lowering": 0}}},
			{"conv", common.GenOptions{Opt: map[string]int{"spanless-values": 1}, NoOpt: []string{"typed-direct-rules"}}},
		}
		for _, k := range kinds {
			opts := k.opts
			opts.Package, opts.Start, opts.Types, opts.Document = k.pkg, "main", true, true
			code, err := codegentest.GenerateCode(t, g, opts)
			if err != nil {
				t.Fatalf("%s/%s: %v", c.name, k.pkg, err)
			}
			s := string(code)
			switch k.pkg {
			case "def":
				if !strings.Contains(s, "type Token struct {\n\tSpan") && !strings.Contains(s, "Span\n") {
					t.Errorf("%s: the default parser has no Span on a struct", c.name)
				}
			default:
				if strings.Contains(s, "type TNode[T any] rt.TNode[T]") || strings.Contains(s, "Span: Span{Start: int(D(n)") && !strings.Contains(s, "Error{Span") {
					t.Errorf("%s/%s: the spanless parser declares ranged nodes", c.name, k.pkg)
				}
				if k.pkg == "span" {
					v := strings.Contains(s, "NewMatchV(") || strings.Contains(s, "NewMatchOrdinaryV(")
					full := strings.Contains(s, ".NewMatch(") || strings.Contains(s, ".NewMatchOrdinary(")
					got := map[[2]bool]string{{true, false}: "V", {false, true}: "full", {true, true}: "mixed", {false, false}: "none"}[[2]bool{v, full}]
					if ranged := strings.Contains(s, "Ranged: true"); ranged != (c.cells != "V") {
						t.Errorf("%s: hooks Ranged = %v with cells %q", c.name, ranged, c.cells)
					}
					if got != c.cells {
						t.Errorf("%s: the string cells are %q (without ranges %v, with %v), want %q", c.name, got, v, full, c.cells)
					}
				}
			}
			write(fmt.Sprintf("c%d/%s/parser.go", i, k.pkg), s)
		}
		inputs := fmt.Sprintf("%#v", c.inputs)
		write(fmt.Sprintf("c%d/cmp_test.go", i), strings.NewReplacer("INPUTS", inputs, "CASE", fmt.Sprint(i)).Replace(spanlessTest))
	}
	cmd := childexec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("spanless values: %v\n%s", err, out)
	}
}

const spanlessTest = `package c_CASE
import (
 "encoding/json"
 "math/rand"
 "strings"
 "testing"
 "unicode/utf8"
 def "spanlessvalues/cCASE/def"
 span "spanlessvalues/cCASE/span"
 conv "spanlessvalues/cCASE/conv"
)
var inputs = INPUTS
// erase decodes the JSON of a value and removes the Start and End of the Span of every object that is not an Error or a Missing
// (the embedded Span marshals as the two fields).
func erase(t *testing.T, v any) string {
 t.Helper()
 b, err := json.Marshal(v); if err != nil { t.Fatal(err) }
 var x any
 if err := json.Unmarshal(b, &x); err != nil { t.Fatal(err) }
 var walk func(any) any
 walk = func(x any) any {
  switch x := x.(type) {
  case map[string]any:
   _, hasMessage := x["Message"]
   for k, v := range x { x[k] = walk(v); if (k == "Start" || k == "End") && !hasMessage { delete(x, k) } }
  case []any:
   for i := range x { x[i] = walk(x[i]) }
  }
  return x
 }
 out, _ := json.Marshal(walk(x))
 return string(out)
}
func str(err error) string { if err == nil { return "" }; return err.Error() }
func hasSpan(t *testing.T, v any) bool { t.Helper(); b, _ := json.Marshal(v); return strings.Contains(string(b), "\"Start\"") }
func TestBatchEqual(t *testing.T) {
 anySpan := false
 for _, in := range inputs {
  a, ea := def.ParseValue(in)
  b, eb := span.ParseValue(in)
  c, ec := conv.ParseValue(in)
  want := erase(t, a)
  if erase(t, b) != want || erase(t, c) != want || str(ea) != str(eb) || str(ea) != str(ec) {
   t.Errorf("%q: default %s (%v); spanless %s (%v); converting %s (%v)", in, want, ea, erase(t, b), eb, erase(t, c), ec)
  }
  if ea == nil && hasSpan(t, b) { t.Errorf("%q: the spanless value has a Span: %s", in, mustJSON(b)) }
  anySpan = anySpan || (ea == nil && hasSpan(t, a))
 }
 if !anySpan { t.Error("no default value has a Span (the test cannot tell the forms apart)") }
 // The comparison tells values apart: another input gives another value.
 a, _ := def.ParseValue(inputs[len(inputs)-1])
 b, _ := span.ParseValue(inputs[1])
 if erase(t, a) == erase(t, b) && inputs[len(inputs)-1] != inputs[1] { t.Error("the comparison does not tell different inputs apart") }
}
func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
func TestDocumentEqual(t *testing.T) {
 rng := rand.New(rand.NewSource(7))
 for _, in := range inputs {
  d, err := def.NewDocument(in); if err != nil { t.Fatal(err) }
  s, err := span.NewDocument(in); if err != nil { t.Fatal(err) }
  for i := 0; i < 30; i++ {
   n := utf8.RuneCountInString(d.Text()) // positions are in code points
   lo := rng.Intn(n + 1); hi := lo + rng.Intn(n-lo+1)
   ins := []string{"", "a", "b ", " ", "é", "1"}[rng.Intn(6)]
   if err := d.Edit(lo, hi, ins); err != nil { t.Fatal(err) }
   if err := s.Edit(lo, hi, ins); err != nil { t.Fatal(err) }
   av, ea := d.ParseValue(); bv, eb := s.ParseValue()
   a, b := def.MaterializeValue(av), span.MaterializeValue(bv)
   if erase(t, a) != erase(t, b) || str(ea) != str(eb) {
    t.Fatalf("after edit %d of %q: default %s (%v); spanless %s (%v)", i, in, erase(t, a), ea, erase(t, b), eb)
   }
  }
 }
}
`
