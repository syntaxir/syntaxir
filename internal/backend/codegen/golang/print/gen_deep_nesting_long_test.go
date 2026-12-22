//go:build sxir_long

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

// TestGeneratedDeepNesting parses, under a goroutine stack far smaller than the host recursion of
// the generated default depth limit would need, inputs that nest exactly to that limit and one
// level past it. Each parse must succeed at the limit and fail one level past it with a LimitError
// of kind LimitDepth, as a tree (Parse) and as a value (ParseValue), by itself and on a Document
// before and after edits, for the direct and the conversion forms of the typed rules: a generated
// parser nests past its threshold on explicit frames, and the walks over the result (the
// publication of values, including nodes of a recursive named node type, and their conversion back
// where an action reads a field of an open type; the conversion of a Node result into typed values;
// the moves of the results that a typed Document reuses after an edit, and the copies of CloneValue)
// keep their own stacks, so neither the size of the rule frames nor the depth reaches the goroutine
// stack.
func TestGeneratedDeepNesting(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedDeepNesting)
}

// deepNestingStack is the maximum goroutine stack of the child. The host recursion of 100,000
// levels needs more than that on every case: the frames of the paren rule alone take hundreds of
// bytes per level.
const deepNestingStack = 4 << 20

func testGeneratedDeepNesting(t *testing.T) {
	var big strings.Builder
	big.WriteString("@start\nrule main = R $$\nrule R = (\n")
	for i := range 48 {
		fmt.Fprintf(&big, "  \"k%02d\"", i)
		for j := range 8 {
			fmt.Fprintf(&big, " c%d_%d:X", i, j)
		}
		big.WriteString(" r:R\n  /")
	}
	big.WriteString(" \"(\" r:R \")\"\n  / \"x\"\n)\nrule X = [a-z]\n")
	cases := []struct {
		name, src, open, base, close string
	}{
		{"paren", "@start\nrule main = R $$\nrule R = \"(\" r:R \")\" / \"x\"\n", "(", "x", ")"},
		{"typed paren", "@start\nrule main int = v:R $$ => $v\nrule R int = (\"(\" r:R \")\" => $r + 1) / (\"x\" => 0)\n", "(", "x", ")"},
		{"prefix operator", "@start\nrule main = E $$\nrule E = #operators {\n    operand \"x\"\n    level { prefix \"-\" }\n}\n", "-", "x", ""},
		{"right infix operator", "@start\nrule main = E $$\nrule E = #operators {\n    operand \"x\"\n    level { infix right \"^\" }\n}\n", "x^", "x", ""},
		{"large rule frame", big.String(), "k47abcdefgh", "x", ""},
		{"recursive named node type", "type Tree = node[[]Tree]\n@start\nrule main Tree = t:tree $$ => $t\nrule tree Tree = \"(\" ts:tree* \")\" => Tree{$ts}\n", "(", "()", ")"},
		// An action reads a field of an open type that holds such a node, which the conversion forms
		// convert back to a value of the typed library.
		{"open field read by an action", "type Tree = node[[]Tree]\ntype W = { V _ }\n@start\nrule main = w:wrap $$ => $w.V\nrule wrap W = t:tree => W{V: $t}\nrule tree Tree = \"(\" ts:tree* \")\" => Tree{$ts}\n", "(", "()", ")"},
	}
	dir := t.TempDir()
	write := func(name, src string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("deepnesting", codegentest.PatchedLib(t)))
	var imports, parses, values strings.Builder
	for i, c := range cases {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, conv := range []bool{false, true} {
			pkg := fmt.Sprintf("g%d_%v", i, conv)
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", Types: true, Document: true, NoOpt: codegentest.ConvertIf(conv)})
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			write(pkg+"/parser.go", string(code))
			fmt.Fprintf(&imports, "\t%s \"deepnesting/%s\"\n", pkg, pkg)
			name := fmt.Sprintf("%s (conversion %v)", c.name, conv)
			for _, api := range []struct {
				name string
				out  *strings.Builder
			}{{"Parse", &parses}, {"ParseValue", &values}} {
				fmt.Fprintf(api.out, "\trun(%q, %q, %q, %q, %q,\n", name, api.name, c.open, c.base, c.close)
				fmt.Fprintf(api.out, "\t\tfunc(s string, d uint64) error { _, err := %s.%s(s, %s.WithLimits(%s.Limits{Depth: d})); return err },\n", pkg, api.name, pkg, pkg)
				// A typed Document that parses into typed values copies its results with CloneValue,
				// which walks them as deep as they nest.
				result := "_, err := d." + api.name + "()"
				if api.name == "ParseValue" && strings.Contains(string(code), "\nfunc CloneValue(") {
					result = "v, err := d.ParseValue(); if err == nil { _ = " + pkg + ".CloneValue(v) }"
				}
				fmt.Fprintf(api.out, "\t\tfunc(s string) (editor, func() error, error) { d, err := %s.NewDocument(s); if err != nil { return nil, nil, err }; return d, func() error { %s; return err }, nil })\n", pkg, result)
			}
		}
	}
	// Sequences of nestings past the threshold, which together nest past the limit: the plain call, the
	// call with captures and the levels of an Operators Rule give their depth back when they end.
	siblingCases := []struct{ name, src, unit string }{
		{"plain paren", "@start\nrule main = R+ $$\nrule R = \"(\" R \")\" / \"x\"\n", input0("(", "x", ")", deepSiblingNesting)},
		{"captured paren", "@start\nrule main = R+ $$\nrule R = \"(\" r:R \")\" / \"x\"\n", input0("(", "x", ")", deepSiblingNesting)},
		{"prefix operator", "@start\nrule main = E+ $$\nrule E = #operators {\n    operand \"x\"\n    level { prefix \"-\" }\n}\n", input0("-", "x", "", deepSiblingNesting)},
	}
	for i, c := range siblingCases {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, conv := range []bool{false, true} {
			pkg := fmt.Sprintf("s%d_%v", i, conv)
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", Types: true, NoOpt: codegentest.ConvertIf(conv)})
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			write(pkg+"/parser.go", string(code))
			fmt.Fprintf(&imports, "\t%s \"deepnesting/%s\"\n", pkg, pkg)
			for _, api := range []string{"Parse", "ParseValue"} {
				fmt.Fprintf(&values, "\tsiblings(%q, %q, %q, %d, func(s string) error { _, err := %s.%s(s); return err })\n",
					fmt.Sprintf("%s (conversion %v)", c.name, conv), api, c.unit, deepSiblings, pkg, api)
			}
		}
	}
	write("main/main.go", strings.NewReplacer("IMPORTS", imports.String(), "RUNS", parses.String()+values.String(), "STACK", fmt.Sprint(deepNestingStack)).Replace(deepNestingMain))
	cmd := childexec.Command("go", "run", "./main")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "FAIL") {
		t.Fatalf("%s", out)
	}
	t.Logf("%s", out)
}

// deepSiblingNesting and deepSiblings make the sequences of nestings of TestGeneratedDeepNesting:
// deepSiblings nestings, each past the threshold of the resumable forms, whose depths add up past the
// default limit.
const (
	deepSiblingNesting = 200
	deepSiblings       = 600
)

// input0 is the input function of deepNestingMain.
func input0(open, base, close string, n int) string {
	return strings.Repeat(open, n) + base + strings.Repeat(close, n)
}

// deepNestingMain runs every tree parse before any value parse. For each, it finds, with small depth
// limits, the depth that an input reaches as a function of its nesting (the entries of a level and a
// constant, which the hidden rule of an inline action or the rules around the nesting add), then
// parses with the default limit the deepest input that fits it and the input one level deeper.
const deepNestingMain = `package main

import (
	"errors"
	"fmt"
	"runtime/debug"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
IMPORTS)

// defaultDepth is the default depth limit of a generated parser.
const defaultDepth = 100000

func input(open, base, close string, n int) string {
	return strings.Repeat(open, n) + base + strings.Repeat(close, n)
}

func isDepth(err error) bool {
	var le *sxirruntime.LimitError
	return errors.As(err, &le) && le.Kind == sxirruntime.LimitDepth
}

// editor is the Document of a generated parser.
type editor interface{ Edit(start, end int, text string) error }

func run(name, api, open, base, close string, parse func(string, uint64) error, document func(string) (editor, func() error, error)) {
	// least returns the least depth limit, up to 10, under which the nesting n fits.
	least := func(n int) (uint64, bool) {
		for d := uint64(1); d <= 10; d++ {
			err := parse(input(open, base, close, n), d)
			if err == nil {
				return d, true
			}
			if !isDepth(err) {
				fmt.Printf("FAIL %s %s: nesting %d under limit %d: %v\n", name, api, n, d, err)
				return 0, false
			}
		}
		fmt.Printf("FAIL %s %s: nesting %d fits no limit up to 10\n", name, api, n)
		return 0, false
	}
	// The depth of nesting n is c + k*n.
	var at [3]uint64
	for n := range at {
		d, ok := least(n)
		if !ok {
			return
		}
		at[n] = d
	}
	c, k := at[0], at[1]-at[0]
	if k == 0 || at[2]-at[1] != k {
		fmt.Printf("FAIL %s %s: the depths %v of nestings 0 to 2 do not grow by a constant number of levels\n", name, api, at)
		return
	}
	n := int((defaultDepth - c) / k)
	if err := parse(input(open, base, close, n), 0); err != nil {
		fmt.Printf("FAIL %s %s: nesting %d at the default limit: %v\n", name, api, n, err)
	}
	if err := parse(input(open, base, close, n+1), 0); !isDepth(err) {
		fmt.Printf("FAIL %s %s: nesting %d past the default limit: %v\n", name, api, n+1, err)
	}
	fmt.Printf("%s %s: nesting %d fits, %d does not\n", name, api, n, n+1)
	// The Document parses the input that fits, again after an edit of its innermost part, and after an
	// edit that nests it once more, which may complete or fail by the limit: the Document answers the
	// inner nesting from the results that it kept, which do not nest, and moves them whole. It fails
	// after an edit of the innermost part again, when no result of the earlier parses answers a call
	// around it.
	in := input(open, base, close, n)
	d, parseDoc, err := document(in)
	if err != nil {
		fmt.Printf("FAIL %s Document %s: %v\n", name, api, err)
		return
	}
	if err := parseDoc(); err != nil {
		fmt.Printf("FAIL %s Document %s: nesting %d: %v\n", name, api, n, err)
	}
	inner := len(open) * n
	if err := d.Edit(inner, inner+len(base), base); err != nil {
		fmt.Printf("FAIL %s Document %s: edit: %v\n", name, api, err)
		return
	}
	if err := parseDoc(); err != nil {
		fmt.Printf("FAIL %s Document %s: nesting %d after an edit: %v\n", name, api, n, err)
	}
	if err := d.Edit(len(in), len(in), close); err != nil {
		fmt.Printf("FAIL %s Document %s: edit: %v\n", name, api, err)
		return
	}
	if err := d.Edit(0, 0, open); err != nil {
		fmt.Printf("FAIL %s Document %s: edit: %v\n", name, api, err)
		return
	}
	if err := parseDoc(); err != nil && !isDepth(err) {
		fmt.Printf("FAIL %s Document %s: nesting %d after an edit that keeps the inner results: %v\n", name, api, n+1, err)
	}
	inner += len(open)
	if err := d.Edit(inner, inner+len(base), base); err != nil {
		fmt.Printf("FAIL %s Document %s: edit: %v\n", name, api, err)
		return
	}
	if err := parseDoc(); !isDepth(err) {
		fmt.Printf("FAIL %s Document %s: nesting %d after an edit: %v\n", name, api, n+1, err)
	}
	fmt.Printf("%s Document %s: nesting %d fits before and after an edit, %d does not\n", name, api, n, n+1)
}

// siblings parses k copies of the nesting unit in a row, which must succeed with the default limit:
// each nesting gives its depth back when it ends.
func siblings(name, api, unit string, k int, parse func(string) error) {
	if err := parse(strings.Repeat(unit, k)); err != nil {
		fmt.Printf("FAIL %s %s: %d nestings in a row: %v\n", name, api, k, err)
		return
	}
	fmt.Printf("%s %s: %d nestings in a row fit\n", name, api, k)
}

func main() {
	debug.SetMaxStack(STACK)
RUNS}
`
