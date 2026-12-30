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
		name, grammar, test string
		document            bool
	}{
		{"values", deepConversionGrammar, deepConversionValues, false},
		{"document", deepConversionGrammar, deepConversionValues + deepConversionDocument, true},
		{"stream", deepStreamGrammar, deepConversionStream, false},
	} {
		g, err := parseTest(c.grammar)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		start := "sum"
		if c.name == "stream" {
			start = "main"
		}
		// Every rule converts, also those whose values the parser could build directly.
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: c.name, Start: start, Types: true, Document: c.document, Stream: c.name == "stream", NoOpt: codegentest.ConvertIf(true)})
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
// 4 MiB through every entry point that converts: ParseValue and its reader forms, ParseRuleValue, the elements of a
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
	for _, c := range [][2]string{
		{"values", "sum"}, {"values", "named"}, {"values", "untyped"}, {"values", "operators"}, {"values", "left"}, {"values", "right"}, {"values", "memo"},
		{"document", "sum"}, {"stream", "elements"},
	} {
		out, err := runDeepConversion(dir, "-run", "^TestDeep$/^"+c[1]+"$", "./"+c[0])
		if err == nil || !strings.Contains(out, "goroutine stack exceeds 4194304-byte limit") {
			t.Errorf("%s of %s: a converter that recurses over the value passes: %v\n%.2000s", c[1], c[0], err, out)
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
func Small(f func()) {
 defer debug.SetMaxStack(debug.SetMaxStack(4 << 20))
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
 {"untyped", func(n int) string { return same.Repeat("1", "+", n) }, func(v any) (n int) {
  for x := v.(*Pair).L; ; n++ {
   node, ok := x.(*TNode[any])
   if !ok { return n }
   x = node.Value.([]any)[0]
  }
 }},
 {"left", func(n int) string { return strings.Repeat("x", n) }, linkLevels},
 {"right", func(n int) string { return strings.Repeat("x", n) }, linkLevels},
 {"memo", func(n int) string {
  // Blocks of 1,000 characters, and characters of a last block that is not full. The calls nest with the blocks and
  // with the characters of one block.
  return strings.Repeat(strings.Repeat("x", 999)+"|", n/1000) + strings.Repeat("x", n%1000)
 }, func(v any) int { return linkLevels(v) + 1 }},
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
func linkLevels(v any) (n int) {
 for l := v.(*Link); l.Next != nil; l = l.Next { n++ }
 return n
}
func TestDeep(t *testing.T) {
 for _, s := range shapes {
  t.Run(s.rule, func(t *testing.T) {
   for _, n := range []int{100_000, 1_000_000} {
    text := s.text(n)
    same.Small(func() {
     v, err := ParseRuleValue(s.rule, text, limits)
     if err != nil { t.Errorf("%d levels: %v", n, err); return }
     if got := s.levels(v); got != n { t.Errorf("%d levels, want %d", got, n) }
    })
   }
  })
 }
}
func TestDeepEntries(t *testing.T) {
 for _, n := range []int{100_000, 1_000_000} {
  text := same.Repeat("1", "+2", n)
  for name, parse := range map[string]func() (Expr, error){
   "ParseValue": func() (Expr, error) { return ParseValue(text, limits) },
   "ParseValueReader": func() (Expr, error) { return ParseValueReader(strings.NewReader(text), limits) },
   "ParseValueReaderAt": func() (Expr, error) { return ParseValueReaderAt(strings.NewReader(text), int64(len(text)), limits) },
  } {
   same.Small(func() {
    v, err := parse()
    if err != nil { t.Errorf("%s of %d levels: %v", name, n, err); return }
    if got := exprLevels(v); got != n { t.Errorf("%s: %d levels, want %d", name, got, n) }
   })
  }
 }
}
// recursive runs f with the converter that recurses over the whole value.
func recursive(f func()) {
 defer func(d int) { astConvDepth = d }(astConvDepth)
 astConvDepth = 1 << 30
 f()
}
func TestEqualsRecursion(t *testing.T) {
 for _, s := range shapes {
  for _, n := range []int{0, 1, 2, 127, 128, 254, 255, 256, 257, 258, 511, 512, 513, 3000} {
   if s.rule == "memo" && n == 0 { continue }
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
