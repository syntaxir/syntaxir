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

// lenCases are grammars whose actions take the len of string nodes made in different places. Each reads the len of
// every match of text, which the inputs make long. plain counts the string cells that keep neither a range nor a
// width in the parser of the grammar.
var lenCases = []struct {
	name, grammar, input string
	plain                int
}{
	{"own", `type T = { N int }
@start
rule main T = t:[a-zé]+ #atomic $$ => T{N: len($t)}`, "TEXT", 0},
	// The rule runs at each closing parenthesis, over the same text.
	{"predicate", `type T = { N int }
@start
rule main T = e r $$ => T{N: 1}
rule e = "(" e? (r ")")?
rule r = x:((([aé] / "-" [aé])*) #atomic) {len($x) != 7}`, "((((((((TEXT", 0},
	{"called", `type T = { N int; M int; O int }
@start
rule main T = a:word "," b:num "," c:(num / word) $$ => T{N: len($a), M: len($b), O: len($c)}
rule word = t:[a-zé]+ #atomic "!"? => $t
rule num node[string] = [a-zé]+ #atomic`, "TEXT!,TEXT,TEXT", 0},
	{"left-recursive", `type T = { N int }
@start
rule main T = a:l $$ => T{N: len($a)}
rule l = (l "," x:[a-zé]+ #atomic => $x) / [a-zé]+ #atomic`, "TEXT,TEXT,TEXT", 0},
	{"optional", `type T = { N int }
@start
rule main T = a:(x:[a-zé]+ #atomic => $x)? {$a != nil && len($a) > 1} $$ => T{N: 2}`, "TEXT", 0},
	{"field", `type W = { S node[string] }
type T = { N int }
@start
rule main T = w:word $$ => T{N: len($w.S)}
rule word W = t:[a-zé]+ #atomic => W{S: $t}`, "TEXT", 0},
	{"elements", `type T = { N []int }
@start
rule main T = ws:word+ $$ => T{N: map($ws.Value, (w) => len(w))}
rule word node[string] = t:[a-zé]+ #atomic ";" => $t`, "TEXT;TEXT;", 0},
	// Only the capture that the len reads keeps a width.
	{"one-of-two", `type T = { S string; N int }
@start
rule main T = s:[a-z]+ #atomic "," t:[a-zé]+ #atomic $$ => T{S: text($s), N: len($t)}`, "ab,TEXT", 1},
}

// The len of a string node takes no time for the length of its text in a parser generated with spanless-values: the
// node keeps the width of its range where a len reads it, and the library counts no character of a text. The test
// counts the bytes of the texts whose characters the library counts, over the grammars of lenCases, and compares the
// values with those of the parser with ranges. The control builds the same parsers with a library whose cells forget
// the width, which must count the texts.
func TestSpanlessLenCountsNoText(t *testing.T) {
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds standalone generated parsers")
	}
	const count, sized = "utf8.RuneCountInString(m.Value)", "sized: true"
	lib := func(forget bool) string {
		found := 0
		dir := codegentest.LibCopyWith(t, func(name, src string) string {
			switch name {
			case "action_value_lib.go":
				found += strings.Count(src, count)
				return strings.Replace(src, count, "countText(m.Value)", 1) + `
// CountedText is the number of bytes of the texts whose characters countText counted.
var CountedText int

func countText(s string) int {
	CountedText += len(s)
	return utf8.RuneCountInString(s)
}
`
			case "typed.go":
				found += strings.Count(src, sized)
				if forget {
					return strings.Replace(src, sized, "sized: false", 1)
				}
			}
			return src
		}, nil)
		if found != 2 {
			t.Fatalf("the library has %d of the places %q and %q, want one of each", found, count, sized)
		}
		return dir
	}
	for _, forget := range []bool{false, true} {
		dir := t.TempDir()
		write := func(name, text string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		write("go.mod", codegentest.GoModAt("spanlesslen", lib(forget)))
		var imports, checks strings.Builder
		for i, c := range lenCases {
			g, err := parseTest(c.grammar)
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			for _, k := range []struct {
				pkg  string
				opts common.GenOptions
			}{
				{"def", common.GenOptions{}},
				{"span", common.GenOptions{Opt: map[string]int{"spanless-values": 1}}},
				{"dynamic", common.GenOptions{Opt: map[string]int{"spanless-values": 1}, NoOpt: []string{"typed-lowering"}}},
			} {
				opts := k.opts
				opts.Start, opts.Types = "main", true
				pkg := fmt.Sprintf("%s%d", k.pkg, i)
				code := codegentest.GeneratePackageIn(t, dir, "spanlesslen", pkg, g, opts)
				if n := strings.Count(code, "NewMatchV(") + strings.Count(code, "NewMatchOrdinaryV("); k.pkg == "span" && n != c.plain {
					t.Errorf("%s: %d string cells keep neither a range nor a width, want %d", c.name, n, c.plain)
				}
				fmt.Fprintf(&imports, "\t%s \"spanlesslen/%[1]s\"\n", pkg)
			}
			// A field and the elements of a list are read back from cells that keep their range.
			counts := forget && c.name != "field" && c.name != "elements"
			fmt.Fprintf(&checks, "\tcheck(t, %q, strings.ReplaceAll(%q, \"TEXT\", text), %t, value(def%d.ParseValue), value(span%[4]d.ParseValue), value(dynamic%[4]d.ParseValue))\n", c.name, c.input, counts, i)
		}
		write("len_test.go", `package spanlesslen

import (
	"encoding/json"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/libgo"
`+imports.String()+`)

func value[T any](parse func(string, ...runtime.ParseOption) (T, error)) func(string) (string, error) {
	return func(in string) (string, error) {
		v, err := parse(in)
		b, _ := json.Marshal(v)
		return string(b), err
	}
}

// check parses in, compares the value of each spanless parser with that of the one with ranges, whose structs of
// these grammars hold ints and strings only, and the bytes that the library counted with none.
func check(t *testing.T, name, in string, counts bool, def func(string) (string, error), spanless ...func(string) (string, error)) {
	t.Helper()
	want, err := def(in)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	for i, parse := range spanless {
		libgo.CountedText = 0
		got, err := parse(in)
		if err != nil {
			t.Errorf("%s/%d: %v", name, i, err)
		}
		if fields := strings.TrimPrefix(got, "{"); !strings.HasSuffix(want, fields) {
			t.Errorf("%s/%d: value %s, want the fields of %s", name, i, got, want)
		}
		if n := libgo.CountedText; (n > 0) != counts {
			t.Errorf("%s/%d: the library counted the characters of %d bytes of text, want some: %t", name, i, n, counts)
		}
	}
}

func TestLen(t *testing.T) {
	text := strings.Repeat("aé", 500)
`+checks.String()+`}
`)
		cmd := childexec.Command("go", "test", "./...")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("widths forgotten: %t: %v\n%s", forget, err, out)
		}
	}
}
