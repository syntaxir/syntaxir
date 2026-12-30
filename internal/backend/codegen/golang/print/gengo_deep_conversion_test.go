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

// deepConversionRecursive turns the bound of the converter off for a call.
const deepConversionRecursive = `// recursive runs f with the converter that recurses over the whole value.
func recursive(f func()) {
 defer func(d int) { astConvDepth = d }(astConvDepth)
 astConvDepth = 1 << 30
 f()
}
`

// deepDirectRecursive turns the bound of the typed library off for a call, in a copy of the library that has
// DeepWalk (deepDirectModule).
const deepDirectRecursive = `
// recursive runs f with the conversions of the typed library that recurse over the whole value.
func recursive(f func()) {
 defer rt.DeepWalk(rt.DeepWalk(1 << 30))
 f()
}
`

// deepConversionGrammar has one start rule for each way in which the values of a parse nest as deep as the text is
// long, although the calls of the parse do not: left recursion with structs, nodes of a named type and values
// without a static type, operators, folds, and right recursion whose calls the memo answers.
const deepConversionGrammar = `type Num = { V node[string] }
type Sum = { Left Expr; Right Num; T string; Op node[_]; Again node[_] }
type Bin = { Left Expr; Op node[string]; Right Expr }
type Expr ~ Num | Sum | Bin
type Tree = node[(Branch, node[string])]
type Branch ~ Tree | node[string]
type Pair = { L _; N node[_] }
type Link = { Next *Link }
type Wrap = node[(_, node[string])]
type Box = { V _ }
type Open = node[_]
type Opened = { A Open; V _ }
type W = node[(*W, _)]
type Row = { V W }
type Rows = { Items node[[]Row] }
type Many = { Items []Many }
type Maybe = { Next *(Maybe, int) }
@start(default)
rule sum Expr = e:sums $$ => $e
rule sums Expr = add / num
rule add Sum = l:sums o:"+" r:num => Sum{Left: $l, Right: $r, T: text($r.V), Op: $o, Again: $o}
rule num Num = t:[0-9] => Num{V: $t}
@start
rule named Branch = t:trees $$ => $t
rule trees Branch = grown / "."
rule grown Tree = trees "+"
@start
rule untyped Pair = v:any $$ => Pair{L: $v, N: $v}
rule any = any "+" / "1"
@start
rule operators Expr = e:ops $$ => $e
rule ops Expr = #operators {
	operand num
	level { infix left "-" => Bin{Left: $lhs, Op: $op, Right: $rhs} }
}
@start
rule left Link = xs:"x"* $$ => foldl(Link{}, $xs, (acc, x) => Link{Next: acc})
@start
rule right Link = xs:"x"* $$ => foldr(Link{}, $xs, (acc, x) => Link{Next: acc})
@start
rule memo Link = b:blocks $$ => $b
rule blocks Link = later / link
rule later Link = "x"* "|" b:blocks { $b == nil } => $b
rule link Link = ("x" / "|") n:link? => Link{Next: $n}
@start
rule mixed Box = w:wraps $$ => Box{V: $w}
rule wraps = wrapped / "."
rule wrapped Wrap = wraps "+"
@start
rule list Many = m:manys $$ => $m
rule manys Many = more / one
rule more Many = m:manys "+" => Many{Items: []Many{$m}}
rule one Many = "." => Many{Items: []Many{}}
@start
rule optional Maybe = m:maybes $$ => $m
rule maybes Maybe = some / none
rule some Maybe = m:maybes "+" => Maybe{Next: ($m, 1)}
rule none Maybe = "." => Maybe{Next: nil}
@start
rule moved Pair = p:again $$ => Pair{L: $p.L, N: $p.N}
rule again Pair = v:any => Pair{L: $v, N: $v}
@start
rule open Opened = v:opens $$ => Opened{A: $v, V: $v}
rule opens Open = opened / closed
rule opened Open = opens "+"
rule closed Open = "."
@start
rule many Rows = xs:row* $$ => Rows{Items: $xs}
rule row Row = v:chain ";" => Row{V: $v}
rule chain W = chain? tail
rule tail = "(" plain ")" / "+"
rule plain = plain "-" / chain
@start
rule back Box = b:held $$ => Box{V: $b.V}
rule held Box = v:chain => Box{V: $v}
@start
rule reopen Box = b:keep $$ => Box{V: $b.V}
rule keep Box = v:opens => Box{V: $v}
`

// deepDirectGrammar is deepConversionGrammar for a parser that builds the values in its actions, which a call of text
// on what a field holds would prevent.
var deepDirectGrammar = strings.Replace(deepConversionGrammar, "text($r.V)", `"2"`, 1)

// deepValueGrammar has nodes of named types that nest and whose value is no tuple or list of its own: an optional
// tuple, an optional list and a join of tuples that share a Go type. A parser converts them from nodes, whether or
// not it could build the other values directly.
const deepValueGrammar = `type Opt = node[*(*Opt, node[string])]
type Chain = node[*[]Chain]
type Joined = node[(*Joined, node[string]) | (Joined, node[string])]
type Box = { V _ }
@start(default)
rule opt Box = v:opts $$ => Box{V: $v}
rule opts Opt = opts? "+"
@start
rule seq Box = v:seqs $$ => Box{V: $v}
rule seqs Chain = more+ / first+
rule more Chain = v:seqs "+" => $v
rule first Chain = "." v:nothing => $v
rule nothing Chain = never*
rule never Chain = "!" v:seqs => $v
@start
rule joined Box = v:joins $$ => Box{V: $v}
rule joins Joined = joins "+" / joins? "."
@start
rule optMoved Box = b:keepOpt $$ => Box{V: $b.V}
rule keepOpt Box = v:opts => Box{V: $v}
@start
rule seqMoved Box = b:keepSeq $$ => Box{V: $b.V}
rule keepSeq Box = v:seqs => Box{V: $v}
@start
rule joinedMoved Box = b:keepJoined $$ => Box{V: $b.V}
rule keepJoined Box = v:joins => Box{V: $v}
`

// deepStreamGrammar hands the caller elements that nest in the same way.
const deepStreamGrammar = `type Num = { V node[string] }
type Sum = { Left Expr; Right Num; T string }
type Expr ~ Num | Sum
rule main = (e:sums ";" => $e)* #stream $$
rule sums Expr = add / num
rule add Sum = l:sums "+" r:num => Sum{Left: $l, Right: $r, T: text($r.V)}
rule num Num = t:[0-9] => Num{V: $t}
`

// deepConversionModule writes the parsers of the deep conversion tests into a module. depth, if not empty, replaces
// the declaration of the depth that a converter reaches on the stack.
func deepConversionModule(t *testing.T, depth string) string {
	t.Helper()
	codegentest.NeedsBudgetControls(t)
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
	write("same/same.go", deepConversionSame)
	for _, c := range []struct {
		name, start, grammar, test string
		document                   bool
	}{
		{"values", "sum", deepConversionGrammar, deepConversionValues + deepConversionRecursive, false},
		{"document", "sum", deepConversionGrammar, deepConversionValues + deepConversionRecursive + deepConversionDocument, true},
		{"stream", "main", deepStreamGrammar, deepConversionStream, false},
		{"nodevalues", "opt", deepValueGrammar, deepNodeValues + deepConversionRecursive, false},
		{"nodevaluesdefault", "opt", deepValueGrammar, deepNodeValues + deepConversionRecursive, false},
		{"nodevaluesdocument", "opt", deepValueGrammar, deepNodeValues + deepConversionRecursive + deepNodeDocument, true},
	} {
		g, err := parseTest(c.grammar)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		// Every rule converts, also those whose values the parser could build directly, but in nodevaluesdefault, whose
		// parser has to choose this itself.
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: c.name, Start: c.start, Types: true, Document: c.document, Stream: c.name == "stream", NoOpt: codegentest.ConvertIf(c.name != "nodevaluesdefault")})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		const decl = "const astConvDepth = 256\n"
		if n := strings.Count(string(code), decl); n != 1 {
			t.Fatalf("%s: %d declarations of the depth on the stack, want 1", c.name, n)
		}
		write(c.name+"/parser.go", strings.Replace(string(code), decl, depth+"\n", 1))
		write(c.name+"/parser_test.go", strings.Replace(c.test, "PACKAGE", c.name, 1))
	}
	return dir
}

func runDeepConversion(dir string, args ...string) (string, error) {
	cmd := childexec.Command("go", append([]string{"test", "-count=1"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestGeneratedDeepConversion converts nodes to typed values of 100,000 and 1,000,000 levels on a goroutine stack of
// at most 4 MiB through every entry point that converts: ParseValue and its reader forms, ParseRuleValue, the elements of a
// stream and MaterializeValue. Around the depth at which the converter leaves the stack, it compares the value and
// its aliases with those of the converter that recurses.
func TestGeneratedDeepConversion(t *testing.T) {
	t.Parallel()
	dir := deepConversionModule(t, "var astConvDepth = 256")
	if out, err := runDeepConversion(dir, "./..."); err != nil {
		t.Fatalf("deep conversion: %v\n%s", err, out)
	}
}

// TestMutantDeepConversionRecurses checks that the deep conversion tests see a converter that recurses over the
// whole value.
func TestMutantDeepConversionRecurses(t *testing.T) {
	t.Parallel()
	dir := deepConversionModule(t, "var astConvDepth = 1 << 30")
	run := map[string][]string{
		"values":   {"TestDeepEntries$/^ParseValue$", "TestDeepEntries$/^ParseValueReader$", "TestDeepEntries$/^ParseValueReaderAt$"},
		"document": {"TestDeep$/^sum$", "TestDeepMaterialize$"},
		"stream":   {"TestDeep$/^elements$", "TestDeepIterator$"},
	}
	for _, rule := range []string{"sum", "named", "untyped", "operators", "left", "right", "memo", "mixed", "list", "optional", "moved", "open", "many", "back", "reopen"} {
		run["values"] = append(run["values"], "TestDeep$/^"+rule+"$")
	}
	for _, rule := range []string{"opt", "seq", "joined", "optMoved", "seqMoved", "joinedMoved"} {
		run["nodevalues"] = append(run["nodevalues"], "TestDeep$/^"+rule+"$")
	}
	overflows(t, dir, run)
}

// overflows checks that each test, given as the regular expression after ^ by the package it is in, overflows the
// stack that the test allows (Stack in deepConversionSame).
func overflows(t *testing.T, dir string, run map[string][]string) {
	t.Helper()
	for pkg, tests := range run {
		for _, test := range tests {
			limit := "goroutine stack exceeds 4194304-byte limit"
			if strings.HasSuffix(test, "/^many$") {
				limit = "goroutine stack exceeds 1048576-byte limit"
			}
			out, err := runDeepConversion(dir, "-run", "^"+test, "./"+pkg)
			if err == nil || !strings.Contains(out, limit) {
				t.Errorf("%s of %s: a conversion that recurses over the value passes: %v\n%.2000s", test, pkg, err, out)
			}
		}
	}
}

// deepDirectModule writes parsers that build the typed values directly into a module with a copy of the library in
// which twalkDepth is a variable with the given value. Each of patch
// replaces its first text in the library with the second.
func deepDirectModule(t *testing.T, depth string, patch ...[2]string) string {
	t.Helper()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds standalone generated parsers")
	}
	const decl = "const twalkDepth = 256\n"
	lib := codegentest.LibCopyWith(t, func(name, src string) string {
		if name != "typed.go" {
			return src
		}
		if n := strings.Count(src, decl); n != 1 {
			t.Fatalf("%d declarations of the depth on the stack, want 1", n)
		}
		for _, change := range patch {
			if n := strings.Count(src, change[0]); n != 1 {
				t.Fatalf("%d times %q, want 1", n, change[0])
			}
			src = strings.Replace(src, change[0], change[1], 1)
		}
		return strings.Replace(src, decl, "var twalkDepth = "+depth+"\n", 1)
	}, map[string]string{"zz_deep.go": "package libgo\n\n// DeepWalk sets the depth on the stack and returns the one before.\nfunc DeepWalk(d int) int {\n\tbefore := twalkDepth\n\ttwalkDepth = d\n\treturn before\n}\n"})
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
	write("go.mod", codegentest.GoModAt("codegentest", lib))
	write("same/same.go", deepConversionSame)
	for name, opts := range map[string]common.GenOptions{
		"values":   {},
		"spanless": {Opt: map[string]int{"spanless-values": 1}},
	} {
		g, err := parseTest(deepDirectGrammar)
		if err != nil {
			t.Fatal(err)
		}
		opts.Package, opts.Start, opts.Types = name, "sum", true
		code, err := codegentest.GenerateCode(t, g, opts)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Contains(string(code), "astConv") {
			t.Fatalf("%s: the parser converts from nodes", name)
		}
		write(name+"/parser.go", string(code))
		// The library makes the public form of a match for each field that holds it.
		test := strings.Replace(deepConversionValues+deepDirectRecursive, " || x.Op != x.Again", "", 1)
		test = strings.Replace(test, "PACKAGE", name, 1)
		write(name+"/parser_test.go", strings.Replace(test, "import (\n", "import (\n rt \"syntaxir.dev/sxir/pkg/runtime/libgo\"\n", 1))
	}
	return dir
}

// TestGeneratedDeepDirect is TestGeneratedDeepConversion for parsers that build the typed values in their actions:
// the public form of what a field holds, and the value that an action reads back from a field, are made on a stack of
// at most 4 MiB for 100,000 and 1,000,000 levels, with the values and aliases of the conversions that recurse.
func TestGeneratedDeepDirect(t *testing.T) {
	t.Parallel()
	dir := deepDirectModule(t, "256")
	if out, err := runDeepConversion(dir, "./..."); err != nil {
		t.Fatalf("deep values: %v\n%s", err, out)
	}
}

// TestMutantDeepDirectRecurses checks that the tests see conversions of the typed library that recurse over the
// whole value. The other shapes nest through structs only, which the actions build one by one.
func TestMutantDeepDirectRecurses(t *testing.T) {
	t.Parallel()
	tests := []string{"TestDeep$/^named$", "TestDeep$/^untyped$", "TestDeep$/^mixed$", "TestDeep$/^moved$", "TestDeep$/^open$", "TestDeep$/^many$", "TestDeep$/^back$", "TestDeep$/^reopen$"}
	overflows(t, deepDirectModule(t, "1 << 30"), map[string][]string{"values": tests, "spanless": tests})
}

// TestMutantDeepDirectKeepsDepth checks that the tests see a conversion that starts at the depth at which the one before
// it in the parse ended its list.
func TestMutantDeepDirectKeepsDepth(t *testing.T) {
	t.Parallel()
	dir := deepDirectModule(t, "256", [2]string{"\tw.running = false\n\tw.depth = before\n", "\tw.running = false\n\t_ = before\n"})
	tests := []string{"TestDeep$/^many$"}
	overflows(t, dir, map[string][]string{"values": tests, "spanless": tests})
}

// TestConverterWithoutNesting checks that a parser whose types do not nest carries nothing of the bound: its
// converter calls itself no deeper than the types are.
func TestConverterWithoutNesting(t *testing.T) {
	codegentest.PinOrdinary(t)
	const flat = `type Num = { V node[string] }
type Row = { Head Num; Rest node[[]Num]; Last *(Num, int) }
type Cell = node[(Num, node[string])]
type Item ~ Row | Cell
@start(default)
rule main node[[]Item] = xs:item* $$ => $xs
rule item Item = row / cell
rule row Row = h:num "," r:num* ";" => Row{Head: $h, Rest: $r, Last: ($h, 1)}
rule cell Cell = num "!"
rule num Num = t:[0-9] => Num{V: $t}
`
	for _, c := range []struct {
		name, grammar string
		convert, want bool
	}{
		{"flat, from nodes", flat, true, false},
		{"flat, direct", flat, false, false},
		{"nesting, from nodes", deepConversionGrammar, true, true},
		{"nesting, direct", deepDirectGrammar, false, true},
	} {
		g, err := parseTest(c.grammar)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Types: true, NoOpt: codegentest.ConvertIf(c.convert)})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if converts := strings.Contains(string(code), "type astConv"); converts != c.convert {
			t.Errorf("%s: converts from nodes: %v", c.name, converts)
		}
		names := []string{"TWalk", "TNest"}
		if c.convert {
			names = []string{"astConvDepth"}
		}
		for _, name := range names {
			if got := strings.Contains(string(code), name); got != c.want {
				t.Errorf("%s: the parser has %s: %v, want %v", c.name, name, got, c.want)
			}
		}
	}
}

// deepConversionSame compares two values with their aliases: the pointers and lists of one stand for those of the
// other one to one. It walks a value with a stack of its own.
const deepConversionSame = `package same
import (
 "fmt"
 "reflect"
 "runtime/debug"
 "strings"
)
// Small runs f on a goroutine whose stack may grow to 4 MiB.
func Small(f func()) { SmallTo(4 << 20, f) }
// Stack returns the size to which the stack may grow for the shape of a rule: 4 MiB, but 1 MiB for many. Its levels are
// shared among many values, of which the deepest has only about 22,000 levels of a text of 1,000,000: a conversion that recurses
// needs about 4 MiB for them, more or less with the architecture, and the bounded one at most 256 KiB.
func Stack(rule string) int {
 if rule == "many" { return 1 << 20 }
 return 4 << 20
}
// SmallTo runs f on a goroutine whose stack may grow to the given size.
func SmallTo(size int, f func()) {
 defer debug.SetMaxStack(debug.SetMaxStack(size))
 done := make(chan struct{})
 go func() { defer close(done); f() }()
 <-done
}
// Repeat returns first and n times next.
func Repeat(first, next string, n int) string { return first + strings.Repeat(next, n) }
type ref struct { t reflect.Type; p uintptr; n int }
func Check(got, want any) error {
 there, back := map[ref]ref{}, map[ref]ref{}
 type pair struct { a, b reflect.Value }
 todo := []pair{{reflect.ValueOf(&got).Elem(), reflect.ValueOf(&want).Elem()}}
 for len(todo) > 0 {
  x := todo[len(todo)-1]
  todo = todo[:len(todo)-1]
  a, b := x.a, x.b
  if a.Kind() == reflect.Interface {
   if a.IsNil() != b.IsNil() { return fmt.Errorf("nil and not nil") }
   if a.IsNil() { continue }
   a, b = a.Elem(), b.Elem()
  }
  if a.Type() != b.Type() { return fmt.Errorf("types %v and %v", a.Type(), b.Type()) }
  switch a.Kind() {
  case reflect.Pointer, reflect.Slice:
   if a.IsNil() != b.IsNil() { return fmt.Errorf("nil and not nil %v", a.Type()) }
   if a.IsNil() { continue }
   ra, rb := ref{a.Type(), a.Pointer(), 1}, ref{b.Type(), b.Pointer(), 1}
   if a.Kind() == reflect.Slice {
    ra.n, rb.n = a.Len(), b.Len()
    if ra.n != rb.n { return fmt.Errorf("lengths %d and %d", ra.n, rb.n) }
    if ra.n == 0 { continue }
   }
   ta, seenA := there[ra]
   tb, seenB := back[rb]
   if seenA != seenB || seenA && (ta != rb || tb != ra) { return fmt.Errorf("aliases of a %v differ", a.Type()) }
   if seenA { continue }
   there[ra], back[rb] = rb, ra
   if a.Kind() == reflect.Pointer { todo = append(todo, pair{a.Elem(), b.Elem()}); continue }
   for i := range ra.n { todo = append(todo, pair{a.Index(i), b.Index(i)}) }
  case reflect.Struct:
   for i := range a.NumField() { todo = append(todo, pair{a.Field(i), b.Field(i)}) }
  default:
   if !a.Equal(b) { return fmt.Errorf("%v and %v", a, b) }
  }
 }
 return nil
}
`

const deepConversionValues = `package PACKAGE
import (
 "codegentest/same"
 "fmt"
 "math"
 "strings"
 "testing"
)
var limits = WithLimits(Limits{Compute: math.MaxUint64, Memory: math.MaxUint64})
// shapes has a text of n levels for each start rule, and the levels of its value.
var shapes = []struct { rule string; text func(n int) string; levels func(v any) int }{
 {"sum", func(n int) string { return same.Repeat("1", "+2", n) }, exprLevels},
 {"operators", func(n int) string { return same.Repeat("1", "-2", n) }, exprLevels},
 {"named", func(n int) string { return same.Repeat(".", "+", n) }, func(v any) (n int) {
  for {
   t, ok := v.(*Tree)
   if !ok { return n }
   v = t.Value.E0
   n++
  }
 }},
 {"untyped", func(n int) string { return same.Repeat("1", "+", n) }, pairLevels},
 {"mixed", func(n int) string { return same.Repeat(".", "+", n) }, func(v any) (n int) {
  v = v.(*Box).V
  for {
   if node, ok := v.(*TNode[any]); ok { v = node.Value.([]any)[0] }
   w, ok := v.(*Wrap)
   if !ok { return n }
   v = w.Value.E0
   n++
  }
 }},
 {"list", func(n int) string { return same.Repeat(".", "+", n) }, func(v any) (n int) {
  for m := v.(*Many); len(m.Items) > 0; m = m.Items[0] { n++ }
  return n
 }},
 {"optional", func(n int) string { return same.Repeat(".", "+", n) }, func(v any) (n int) {
  for m := v.(*Maybe); m.Next != nil; m = m.Next.E0 { n++ }
  return n
 }},
 {"moved", func(n int) string { return same.Repeat("1", "+", n) }, pairLevels},
 {"open", func(n int) string { return same.Repeat(".", "+", n) }, func(v any) int {
  o := v.(*Opened)
  if a, b := levelsIn(o.A), levelsIn(o.V); a != b { return -1 }
  return levelsIn(o.A)
 }},
 {"many", func(n int) string {
  // Each value has 250 more nodes of the type W inside each other than the one before it, then 301 nodes without a type,
  // then 300 more of the type W: a conversion that starts at the depth that the one before it left, and not at 0, nests
  // these 250 on the stack as well.
  var b strings.Builder
  for w := 0; n >= w+602; w += 250 {
   b.WriteString("(" + strings.Repeat("+", 300) + strings.Repeat("-", 300) + ")" + strings.Repeat("+", w) + ";")
   n -= w + 602
  }
  if n > 0 { b.WriteString(strings.Repeat("+", n) + ";") }
  return b.String()
 }, func(v any) (n int) {
  for _, r := range v.(*Rows).Items.Value { n += levelsIn(r.V) }
  return n
 }},
 {"back", chain, func(v any) int { return levelsIn(v.(*Box).V) }},
 {"reopen", func(n int) string { return same.Repeat(".", "+", n) }, func(v any) int { return levelsIn(v.(*Box).V) }},
 {"left", func(n int) string { return strings.Repeat("x", n) }, linkLevels},
 {"right", func(n int) string { return strings.Repeat("x", n) }, linkLevels},
 {"memo", func(n int) string {
  // Blocks of 1,000 characters, and characters of a last block that is not full. The calls nest with the blocks and
  // with the characters of one block.
  return strings.Repeat(strings.Repeat("x", 999)+"|", n/1000) + strings.Repeat("x", n%1000)
 }, func(v any) int { return linkLevels(v) + 1 }},
}
// chain returns a text of n levels: 201 nodes of the type W inside each other, 301 or more nodes without a type inside
// the last of them, and so on inside these, at most 50 times, as the parentheses nest the calls of the parse.
func chain(n int) string {
 blocks := min((n-1)/502, 50)
 if blocks == 0 { return strings.Repeat("+", n) }
 block := strings.Repeat("-", (n-1)/blocks-202) + ")" + strings.Repeat("+", 200)
 return strings.Repeat("(", blocks) + "+" + strings.Repeat(block, blocks) + strings.Repeat("+", (n-1)%blocks)
}
func levelsIn(v any) (n int) {
 for ; ; n++ {
  switch x := v.(type) {
  case *W:
   if x == nil { return n }
   v = x.Value.E1
   if _, ok := v.(*TNode[string]); ok { v = x.Value.E0 }
  case *Open:
   if x.Value == "." { return n }
   v = x.Value.([]any)[0]
  case *TNode[any]:
   kids := x.Value.([]any)
   v = kids[len(kids)-2]
  case *TNode[string]:
   return n
  default:
   return -1
  }
 }
}
func exprLevels(v any) (n int) {
 for {
  switch x := v.(type) {
  case *Sum:
   if x.T != "2" || x.Op != x.Again { return -1 }
   v = x.Left
  case *Bin:
   v = x.Left
  default:
   return n
  }
  n++
 }
}
func pairLevels(v any) (n int) {
 for x := v.(*Pair).L; ; n++ {
  node, ok := x.(*TNode[any])
  if !ok { return n }
  x = node.Value.([]any)[0]
 }
}
func linkLevels(v any) (n int) {
 for l := v.(*Link); l.Next != nil; l = l.Next { n++ }
 return n
}
func TestDeepEntries(t *testing.T) {
 for _, n := range []int{100_000, 1_000_000} {
  text := same.Repeat("1", "+2", n)
  for name, parse := range map[string]func() (Expr, error){
   "ParseValue": func() (Expr, error) { return ParseValue(text, limits) },
   "ParseValueReader": func() (Expr, error) { return ParseValueReader(strings.NewReader(text), limits) },
   "ParseValueReaderAt": func() (Expr, error) { return ParseValueReaderAt(strings.NewReader(text), int64(len(text)), limits) },
  } {
   t.Run(name, func(t *testing.T) {
    same.Small(func() {
     v, err := parse()
     if err != nil { t.Errorf("%d levels: %v", n, err); return }
     if got := exprLevels(v); got != n { t.Errorf("%d levels, want %d", got, n) }
    })
   })
  }
 }
}
` + deepShapeTests

// deepShapeTests tests each of the shapes.
const deepShapeTests = `
func TestDeep(t *testing.T) {
 for _, s := range shapes {
  t.Run(s.rule, func(t *testing.T) {
   for _, n := range []int{100_000, 1_000_000} {
    text := s.text(n)
    same.SmallTo(same.Stack(s.rule), func() {
     v, err := ParseRuleValue(s.rule, text, limits)
     if err != nil { t.Errorf("%d levels: %v", n, err); return }
     if got := s.levels(v); got != n { t.Errorf("%d levels, want %d", got, n) }
    })
   }
  })
 }
}
func TestEqualsRecursion(t *testing.T) {
 for _, s := range shapes {
  for _, n := range []int{0, 1, 2, 127, 128, 254, 255, 256, 257, 258, 511, 512, 513, 3000} {
   if n == 0 && (s.rule == "memo" || s.rule == "back" || strings.HasPrefix(s.rule, "opt") && s.rule != "optional") { continue } // no text
   var want any
   var wantErr error
   recursive(func() { want, wantErr = ParseRuleValue(s.rule, s.text(n)) })
   got, err := ParseRuleValue(s.rule, s.text(n))
   if fmt.Sprint(err) != fmt.Sprint(wantErr) || err != nil { t.Fatalf("%s, %d levels: %v, %v", s.rule, n, err, wantErr) }
   if err := same.Check(got, want); err != nil { t.Errorf("%s, %d levels: %v", s.rule, n, err) }
  }
 }
}
`

// deepNodeValues has the shapes of deepValueGrammar.
const deepNodeValues = `package PACKAGE
import (
 "codegentest/same"
 "fmt"
 "math"
 "strings"
 "testing"
)
var limits = WithLimits(Limits{Compute: math.MaxUint64, Memory: math.MaxUint64})
var shapes = []struct { rule string; text func(n int) string; levels func(v any) int }{
 {"opt", pluses, levelsIn}, {"seq", dotted, levelsIn}, {"joined", dotted, levelsIn},
 {"optMoved", pluses, levelsIn}, {"seqMoved", dotted, levelsIn}, {"joinedMoved", dotted, levelsIn},
}
func pluses(n int) string { return strings.Repeat("+", n) }
func dotted(n int) string { return same.Repeat(".", "+", n) }
func levelsIn(v any) (n int) {
 switch x := v.(*Box).V.(type) {
 case *Opt:
  for ; x != nil; x = x.Value.E0 { n++ }
  return n
 case *Chain:
  // The text without a "+" is a list of an empty one.
  for ; len(x.Value) > 0; x = x.Value[0] { n++ }
  return n - 1
 case *Joined:
  for ; x != nil; x = x.Value.E0 { n++ }
  return n - 1
 }
 return -1
}
` + deepShapeTests

const deepNodeDocument = `
func TestDeepMaterialize(t *testing.T) {
 for _, n := range []int{1, 256, 257, 100_000, 1_000_000} {
  d, err := NewDocument(pluses(n))
  if err != nil { t.Fatal(err) }
  v, err := d.ParseValue(limits)
  if err != nil { t.Fatal(err) }
  same.Small(func() {
   if got := levelsIn(MaterializeValue(v)); got != n { t.Errorf("%d levels, want %d", got, n) }
  })
 }
}
`

const deepConversionDocument = `
func TestDeepMaterialize(t *testing.T) {
 for _, n := range []int{100_000, 1_000_000} {
  d, err := NewDocument(same.Repeat("1", "+2", n))
  if err != nil { t.Fatal(err) }
  v, err := d.ParseValue(limits)
  if err != nil { t.Fatal(err) }
  same.Small(func() {
   if got := exprLevels(MaterializeValue(v)); got != n { t.Errorf("%d levels, want %d", got, n) }
  })
 }
}
func TestMaterializeEqualsParseValue(t *testing.T) {
 for _, n := range []int{0, 1, 255, 256, 257, 600} {
  text := same.Repeat("1", "+2", n)
  var want Expr
  var err error
  recursive(func() { want, err = ParseValue(text) })
  if err != nil { t.Fatal(err) }
  d, err := NewDocument(text)
  if err != nil { t.Fatal(err) }
  v, err := d.ParseValue()
  if err != nil { t.Fatal(err) }
  if err := same.Check(any(MaterializeValue(v)), any(want)); err != nil { t.Errorf("%d levels: %v", n, err) }
 }
}
`

const deepConversionStream = `package stream
import (
 "codegentest/same"
 "math"
 "strings"
 "testing"
)
var limits = WithLimits(Limits{Compute: math.MaxUint64, Memory: math.MaxUint64})
func levels(v any) (n int) {
 for {
  x, ok := v.(*Sum)
  if !ok { return n }
  v = x.Left
  n++
 }
}
func TestDeep(t *testing.T) {
 t.Run("elements", func(t *testing.T) {
  for _, n := range []int{100_000, 1_000_000} {
   text := same.Repeat("1", "+2", n) + ";3;" + same.Repeat("1", "+2", n) + ";"
   var got []int
   same.Small(func() {
    if err := ParseStreamValue(strings.NewReader(text), func(v StreamValue) error { got = append(got, levels(v)); return nil }, limits); err != nil { t.Error(err) }
   })
   if len(got) != 3 || got[0] != n || got[1] != 0 || got[2] != n { t.Errorf("elements of %v levels, want %d, 0, %d", got, n, n) }
  }
 })
}
func TestDeepIterator(t *testing.T) {
 const n = 100_000
 same.Small(func() {
  it, err := IterateValue(strings.NewReader(same.Repeat("1", "+2", n)+";"), limits)
  if err != nil { t.Error(err); return }
  defer it.Close()
  v, ok, err := it.Next()
  if got := levels(v); !ok || err != nil || got != n { t.Errorf("%d levels, %v, %v", got, ok, err) }
 })
}
func TestEqualsRecursion(t *testing.T) {
 all := func(text string) (out []StreamValue) {
  if err := ParseStreamValue(strings.NewReader(text), func(v StreamValue) error { out = append(out, v); return nil }); err != nil { t.Fatal(err) }
  return out
 }
 for _, n := range []int{0, 1, 255, 256, 257, 513} {
  text := same.Repeat("1", "+2", n) + ";4;"
  got := all(text)
  astConvDepth = 1 << 30
  want := all(text)
  astConvDepth = 256
  if err := same.Check(got, want); err != nil { t.Errorf("%d levels: %v", n, err) }
 }
}
`
