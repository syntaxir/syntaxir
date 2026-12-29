package print_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

func TestUnsetFieldsReadZeroGeneratedGoParity(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testUnsetFieldsReadZeroGeneratedGoParity)
}

func testUnsetFieldsReadZeroGeneratedGoParity(t *testing.T) {
	goBin := "go"
	codegentest.GeneratedParsersCorpus(t, goBin, codegentest.UnsetZeroCases(), common.GenOptions{})
	codegentest.GeneratedTypesCorpus(t, goBin, codegentest.UnsetZeroCases(), codegentest.ConvertRoute(), 0)
}

// TestZeroStructsAreForgotten checks that an action whose only struct literal is its result forgets
// the zero value of a struct field that it reads: the values made that a typed parser holds after n
// evaluations are those that it holds after one. The parser counts their list in the memory of the
// parse, and the list keeps the structs alive. With typed-lowering, an operand line of an Operators
// Rule is a function that ends as that of a flat rule does, though its rule has no action.
func TestZeroStructsAreForgotten(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds a generated parser")
	}
	codegentest.EachMode(t, testZeroStructsAreForgotten)
}

func testZeroStructsAreForgotten(t *testing.T) {
	for name, row := range map[string]string{
		"rule": `rule row Out = k:out => Out{A: $k.B}`,
		"operand line": `rule row Out = #operators {
    operand k:out => Out{A: $k.B}
    level { infix left "+" => Out{A: $rhs.A} }
}`,
	} {
		t.Run(name, func(t *testing.T) {
			zeroStructsAreForgotten(t, row, map[string]int{typedlower.TypedLowering: 0})
		})
		t.Run(name+" typed-lowering", func(t *testing.T) {
			code := zeroStructsAreForgotten(t, row, typedLoweringOn)
			// The function of a line forgets the values itself; the library does for every other line.
			flat := strings.Contains(code, "(operand line 0 of the Operators Rule, body inlined)")
			if want := name == "operand line"; flat != want {
				t.Errorf("the parser has a function that returns the value of an operand line: %v, want %v", flat, want)
			}
		})
	}
}

// zeroStructsAreForgotten runs zeroStructsConsumer on a list of the values of row, the declaration
// of the rule row, in a parser generated with the settings opt, and returns the code of the parser.
func zeroStructsAreForgotten(t *testing.T, row string, opt map[string]int) string {
	g, err := parseTest(`type In = { N int }
type Out = { A In; B In }
rule main = xs:row* $$ => $xs
` + row + `
rule out Out = "x" => Out{A: In{N: 1}}`)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "zerostructs", Start: "main", Types: true, Opt: opt})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, data := range map[string]string{"go.mod": codegentest.GoMod("zerostructs"), "parser.go": string(code), "zero_test.go": zeroStructsConsumer} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return string(code)
}

const zeroStructsConsumer = `package zerostructs

import (
	"strings"
	"testing"

	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

func TestMade(t *testing.T) {
	made := -1
	wrapped := false
	for _, r := range trules {
		if r.Name != "main" || r.Entry == nil {
			continue
		}
		wrapped = true
		entry := r.Entry
		r.Entry = func(p *sxirrt.TParser) (any, bool) {
			v, ok := entry(p)
			made = len(p.Created)
			return v, ok
		}
	}
	if !wrapped {
		t.Fatal("the start rule has no entry to observe")
	}
	for _, n := range []int{1, 1000} {
		v, err := ParseValue(strings.Repeat("x", n))
		if err != nil {
			t.Fatalf("%d rows: %v", n, err)
		}
		if len(v.Value) != n {
			t.Fatalf("%d rows: %d values", n, len(v.Value))
		}
		if made != 0 {
			t.Errorf("%d rows leave %d values made", n, made)
		}
	}
}
`
