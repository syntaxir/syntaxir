package codegentest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// RangeCase is a grammar whose results every backend must give the same ranges: Want holds, for each
// input of the case, the RangeView of the result of its rule main, or "error: " and the message of
// the parse error. The inputs are ASCII, so that the result is the same in either position unit.
type RangeCase struct {
	Case
	Want []string
}

// ElementRangeCases returns the cases of the ranges of the values that actions build, as "Value and
// Range Details" in spec/language/actions.md gives them: inside the body of a map or filter lambda, a
// value that the action builds takes the range of the lambda's element where it would take the range
// of the rule; a nil element leaves the enclosing range; fold lambdas change nothing; and an int, a
// string or a bool element adds to the range of a list the range in effect where the list is made,
// not the range of its box.
func ElementRangeCases() []RangeCase {
	const item = "rule item = [a-z]\n"
	const types = "type Foo = { A []int }\ntype Bar = { N int }\ntype Pair = { A []int; B Bar }\n"
	return []RangeCase{
		{
			// Each box takes its element's range; the list, whose elements are boxes, the rule's.
			Case: Case{Name: "map at top level", Src: `rule main = " " xs:item* $$ => map($xs, (x) => 1)
` + item, Inputs: []string{" ab", " "}},
			Want: []string{"[1@1-2 1@2-3]@0-3", "[]@0-0"},
		},
		{
			// The inner map's boxes take their own elements' ranges; the inner list, made in the outer
			// lambda, and the struct without node fields take the outer element's range; the struct
			// covers its node fields.
			Case: Case{Name: "struct in an outer map lambda", Src: types + `rule main = f:item " " ys:item* $$ => map($ys, (y) => Pair{A: map(list(y, $f), (x) => 1), B: Bar{N: 1}})
` + item, Inputs: []string{"a bc"}},
			Want: []string{"[Pair@2-3{A:[1@2-3 1@0-1]@2-3 B:Bar@2-3{N:1}} Pair@3-4{A:[1@3-4 1@0-1]@3-4 B:Bar@3-4{N:1}}]@2-4"},
		},
		{
			// A nil element leaves the enclosing range: the rule's at top level, the outer element's
			// inside an outer lambda.
			Case: Case{Name: "nil element", Src: types + `type Out = { Top []Bar; In [][]Bar }
rule main = " " a:item ys:item* $$ => Out{Top: map(list(nil, $a), (x) => Bar{N: 1}), In: map($ys, (y) => map(list(nil), (x) => Bar{N: 2}))}
` + item, Inputs: []string{" ab"}},
			Want: []string{"Out@0-3{In:[[Bar@2-3{N:2}]@2-3]@2-3 Top:[Bar@0-3{N:1} Bar@1-2{N:1}]@0-3}"},
		},
		{
			// A fold lambda keeps the enclosing range; a map inside it uses its own element.
			Case: Case{Name: "map nested in a fold", Src: types + `rule main = " " ys:item* $$ => foldl([]Bar{}, $ys, (acc, y) => concat(acc, map(list(y), (x) => Bar{N: 1})))
` + item, Inputs: []string{" ab"}},
			Want: []string{"[Bar@1-2{N:1} Bar@2-3{N:1}]@1-3"},
		},
		{
			// A fold inside a map body uses the map's element, for its initial value and its lambda.
			Case: Case{Name: "fold nested in a map", Src: types + `rule main = " " ys:item* $$ => map($ys, (y) => foldl(Bar{N: 0}, list(1, 2), (acc, k) => Bar{N: acc.N + k}))
` + item, Inputs: []string{" ab"}},
			Want: []string{"[Bar@1-2{N:3} Bar@2-3{N:3}]@1-3"},
		},
		{
			// concat and filter keep the boxes of a captured list, with the range of the rule that made
			// them, but the lists they make take the range in effect where they are made.
			Case: Case{Name: "captured scalars in concat and filter", Src: types + `rule main = "(" xs:ints ")" $$ => list(Foo{A: concat($xs)}, Foo{A: filter($xs, (v) => true)})
rule ints []int = "ab" => list(1, 2)
`, Inputs: []string{"(ab)"}},
			Want: []string{"[Foo@0-4{A:[1@1-3 2@1-3]@0-4} Foo@0-4{A:[1@1-3 2@1-3]@0-4}]@0-4"},
		},
		{
			Case: Case{Name: "captured scalars filtered in a map lambda", Src: types + `rule main = "(" xs:ints ")" ys:item* $$ => map($ys, (y) => Foo{A: filter($xs, (v) => true)})
rule ints []int = "ab" => list(1, 2)
` + item, Inputs: []string{"(ab)cd"}},
			Want: []string{"[Foo@4-5{A:[1@1-3 2@1-3]@4-5} Foo@5-6{A:[1@1-3 2@1-3]@5-6}]@4-6"},
		},
		{
			// An int, string or bool element has no range of its own on any target: a body over the
			// boxes of a captured list keeps the build range in effect where map is called, not the
			// range of the boxes, at the top level and in an outer map body.
			Case: Case{Name: "map over captured scalars", Src: types + `rule main = "(" xs:ints ")" $$ => map($xs, (v) => Bar{N: v})
rule ints []int = "ab" => list(1, 2)
`, Inputs: []string{"(ab)"}},
			Want: []string{"[Bar@0-4{N:1} Bar@0-4{N:2}]@0-4"},
		},
		{
			Case: Case{Name: "map over captured scalars in a map lambda", Src: types + `rule main = "(" xs:ints ")" ys:item* $$ => map($ys, (y) => map($xs, (v) => Bar{N: v}))
rule ints []int = "ab" => list(1, 2)
` + item, Inputs: []string{"(ab)cd"}},
			Want: []string{"[[Bar@4-5{N:1} Bar@4-5{N:2}]@4-5 [Bar@5-6{N:1} Bar@5-6{N:2}]@5-6]@4-6"},
		},
		{
			// A fused concat pushes the boxes of its map with their elements' ranges; the list it
			// makes, whose elements are boxes, takes the rule's.
			Case: Case{Name: "map in a fused concat", Src: `rule main = " " ys:item* $$ => concat(list(1), map($ys, (y) => 2))
` + item, Inputs: []string{" ab"}},
			Want: []string{"[1@0-3 2@1-2 2@2-3]@0-3"},
		},
		{
			// A failure inside a map body reports the position where the evaluation of the action
			// started, the rule's, not the element's.
			Case: Case{Name: "failure in a map lambda", Src: `rule main = " " d:one ys:item* $$ => map($ys, (y) => $d.(bool))
rule one _ = _ => 1
` + item, Inputs: []string{" ab"}},
			Want: []string{"error: action in main: cannot cast int to bool at input position 0 (line 1, column 1)"},
		},
	}
}

// RangeCases returns the cases of cs without their results.
func RangeCases(cs []RangeCase) []Case {
	out := make([]Case, len(cs))
	for i, c := range cs {
		out[i] = c.Case
	}
	return out
}

// RangeView renders the result n of a parse with the range of every value: a box as its value, a
// string node as its quoted text, an error value as "error", a struct as its type and its fields by
// name, and a tuple or a list as its elements, each followed by "@start-end". RangeViewSource is the
// same function for a generated package, and RangeViewTS for a generated TypeScript parser.
func RangeView(n value.Node) string {
	if !n.IsValid() {
		return "nil"
	}
	at := fmt.Sprintf("@%d-%d", n.Start(), n.End())
	switch n.Kind() {
	case value.KindValue:
		return fmt.Sprint(n.Value()) + at
	case value.KindString:
		return fmt.Sprintf("%q", n.Text()) + at
	case value.KindError:
		return "error" + at
	case value.KindStruct:
		var names []string
		fields := map[string]value.Node{}
		for name, x := range n.Fields() {
			names = append(names, name)
			fields[name] = x
		}
		slices.Sort(names)
		var parts []string
		for _, name := range names {
			// A scalar field prints as its value alone.
			s := fmt.Sprint(fields[name].Value())
			if x := fields[name]; !x.IsValid() || x.Kind() != value.KindValue {
				s = RangeView(x)
			}
			parts = append(parts, name+":"+s)
		}
		return n.Type() + at + "{" + strings.Join(parts, " ") + "}"
	}
	var parts []string
	for _, x := range n.Elems() {
		parts = append(parts, RangeView(x))
	}
	return "[" + strings.Join(parts, " ") + "]" + at
}

// RangeResult is the line of RangeCase.Want for the result n and the error err of a parse.
func RangeResult(n value.Node, err error) string {
	if err != nil {
		return "error: " + err.Error()
	}
	return RangeView(n)
}

// RangeViewSource is RangeView for a generated package, whose name replaces PKG: an expression of
// type func(any) string.
const RangeViewSource = `func() func(any) string {
	var view func(n PKG.Node) string
	view = func(n PKG.Node) string {
		if !n.IsValid() {
			return "nil"
		}
		at := fmt.Sprintf("@%d-%d", n.Start(), n.End())
		switch n.Kind() {
		case PKG.KindValue:
			return fmt.Sprint(n.Value()) + at
		case PKG.KindString:
			return fmt.Sprintf("%q", n.Text()) + at
		case PKG.KindError:
			return "error" + at
		case PKG.KindStruct:
			var names []string
			fields := map[string]PKG.Node{}
			for name, x := range n.Fields() {
				names = append(names, name)
				fields[name] = x
			}
			slices.Sort(names)
			var parts []string
			for _, name := range names {
				s := fmt.Sprint(fields[name].Value())
				if x := fields[name]; !x.IsValid() || x.Kind() != PKG.KindValue {
					s = view(x)
				}
				parts = append(parts, name+":"+s)
			}
			return n.Type() + at + "{" + strings.Join(parts, " ") + "}"
		}
		var parts []string
		for _, x := range n.Elems() {
			parts = append(parts, view(x))
		}
		return "[" + strings.Join(parts, " ") + "]" + at
	}
	return func(x any) string { n, _ := x.(PKG.Node); return view(n) }
}()`

// RangeViewTS is RangeView for the result of a generated TypeScript parser: a function rangeView of
// a Node or null.
const RangeViewTS = `function rangeView(n) {
  if (n === null) {
    return "nil";
  }
  const at = "@" + n.start + "-" + n.end;
  switch (n.type) {
    case "(box)":
      return String(n.box) + at;
    case "string":
      return JSON.stringify(n.text) + at;
    case "error":
    case "missing":
      return "error" + at;
    case "tuple":
    case "list":
    case "(tuple)":
    case "(list)":
      return "[" + n.children.map(rangeView).join(" ") + "]" + at;
  }
  if (n.terminal) {
    return JSON.stringify(n.text) + at;
  }
  const fields = [...n.fields].sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  return n.type + at + "{" + fields.map((f) => f.name + ":" + (f.value !== null && typeof f.value === "object" ? rangeView(f.value) : String(f.value))).join(" ") + "}";
}
`

// rangeMismatches describes the lines of got that differ from the Want of cases, in the order of
// their inputs, for the backend named by target.
func rangeMismatches(target string, cases []RangeCase, got []string) []string {
	var out []string
	k := 0
	for _, c := range cases {
		for i, in := range c.Inputs {
			if k >= len(got) {
				return append(out, fmt.Sprintf("%s: %d results, want more", target, len(got)))
			}
			if got[k] != c.Want[i] {
				out = append(out, fmt.Sprintf("%s: %s: input %q\n got  %s\n want %s", target, c.Name, in, got[k], c.Want[i]))
			}
			k++
		}
	}
	if k != len(got) {
		out = append(out, fmt.Sprintf("%s: %d results, want %d", target, len(got), k))
	}
	return out
}

// GeneratedRangeMismatches generates the Go parser of each case with opts, parses its inputs in
// either position unit and returns a description of every result whose RangeView differs from Want.
func GeneratedRangeMismatches(t *testing.T, goBin string, cases []RangeCase, opts common.GenOptions) []string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", GoModAt("codegentest", LibCopy()))
	var imports, parsers, viewers strings.Builder
	var inputs [][]string
	for i, c := range cases {
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		o := opts
		o.Start = "main"
		GeneratePackage(t, dir, fmt.Sprintf("g%d", i), g, o)
		fmt.Fprintf(&imports, "\tg%d \"codegentest/g%d\"\n", i, i)
		fmt.Fprintf(&parsers, "\tfunc(s string, b bool) (any, error) { u := g%d.CodePoints; if b { u = g%d.Bytes }; n, err := g%d.Parse(s, g%[3]d.WithUnit(u)); return n, err },\n", i, i, i)
		fmt.Fprintf(&viewers, "\t%s,\n", strings.ReplaceAll(RangeViewSource, "PKG", fmt.Sprintf("g%d", i)))
		inputs = append(inputs, c.Inputs)
	}
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
`+imports.String()+`)

var parsers = []func(string, bool) (any, error){
`+parsers.String()+`}

var viewers = []func(any) string{
`+viewers.String()+`}

func main() {
	var inputs [][]string
	data, _ := os.ReadFile(os.Args[1])
	json.Unmarshal(data, &inputs)
	for i, in := range inputs {
		for _, s := range in {
			var lines []string
			for _, bytes := range []bool{false, true} {
				n, err := parsers[i](s, bytes)
				line := viewers[i](n)
				if err != nil {
					line = "error: " + err.Error()
				}
				lines = append(lines, line)
			}
			if lines[0] != lines[1] {
				lines[0] += " (in bytes: " + lines[1] + ")"
			}
			fmt.Println(lines[0])
		}
	}
}
`)
	data, _ := json.Marshal(inputs)
	write("inputs.json", string(data))
	cmd := childexec.Command(goBin, "run", ".", "inputs.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return rangeMismatches("generated Go", cases, strings.Split(strings.TrimSuffix(string(out), "\n"), "\n"))
}

// TSRangeMismatches generates the TypeScript parser of each case with opts, runs it with the Node
// executable on its inputs in either position unit and returns a description of every result whose
// rangeView differs from Want.
func TSRangeMismatches(t *testing.T, cases []RangeCase, opts common.GenOptions) []string {
	t.Helper()
	var got []string
	for _, c := range cases {
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		in, _ := json.Marshal(c.Inputs)
		o := opts
		o.Start = "main"
		out := RunTSGrammarScriptWith(t, g, `import { parse, CodePoints, Bytes } from "./parser.ts";
`+RangeViewTS+`
for (const s of `+string(in)+`) {
  const lines = [CodePoints, Bytes].map((unit) => {
    const r = parse(s, unit);
    return r.error !== null ? "error: " + r.error.message : rangeView(r.node);
  });
  console.log(lines[0] === lines[1] ? lines[0] : lines[0] + " (in bytes: " + lines[1] + ")");
}
`, o)
		got = append(got, strings.Split(strings.TrimSuffix(out, "\n"), "\n")...)
	}
	return rangeMismatches("generated TypeScript", cases, got)
}
