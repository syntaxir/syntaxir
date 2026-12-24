//go:build sxir_long

package common_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// TestGeneratedNestingLimitCall checks that the nesting limit stops a parse at the same call on every
// backend: generated Go parsers, untyped and typed (also with typed-lowering, whose functions hold
// values of static types), and generated TypeScript parsers give the engine's result for inputs that
// nest one call apart around the default limit, through each place where a parse runs past the depth at
// which the generated Go parser leaves the Go stack: the body of a recursive rule called with captures
// and without, and a level of an Operators Rule, through a prefix and a right-associative infix
// operator and a call of the rule from its operand. The engine must complete every nesting but the
// greatest and stop at that one with LimitDepth, so that the inputs straddle the limit by one call.
// Each call at depth makes a value, but the start rule returns a number, so that the results, which the
// comparisons encode, do not nest as deep as the calls. One more grammar takes the text of an atomic
// nesting, whose calls at depth make no value.
func TestGeneratedNestingLimitCall(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedNestingLimitCall)
}

func testGeneratedNestingLimitCall(t *testing.T) {
	// Each parenthesis of these grammars nests two calls: of the rule and of its alternative, or of E and
	// of its level. The brackets nest three: of the alternative, of W and of the rule. So that the inputs
	// nest one call apart, an odd n takes one pair of brackets around the parentheses: the nesting of n
	// is n+1 calls, as in the other cases.
	wrapped := func(close string) func(n int) string {
		return func(n int) string {
			b := n % 2
			p := (n - 2 - 3*b) / 2
			return strings.Repeat("[", b) + strings.Repeat("(", p) + "x" + strings.Repeat(close, p) + strings.Repeat("]", b)
		}
	}
	parens := wrapped(")")
	nests := []struct {
		name, src string
		nest      func(n int) string
	}{
		{"captured paren", "rule main int = t:R $$ => $t\nrule R int = (\"(\" r:R \")\" => $r + 1) / (w:W => $w) / (\"x\" => 0)\nrule W int = \"[\" r:R \"]\" => $r + 1\n", parens},
		{"plain paren", "rule main int = t:R $$ => $t\nrule R int = (\"(\" R \")\" => 1) / (W => 2) / (\"x\" => 0)\nrule W int = \"[\" R \"]\" => 1\n", parens},
		// The value of the enclosing call, of a declared type, is held across the nested call.
		{"static paren", "type P = { D int }\nrule main int = t:R $$ => $t.D\nrule R P = (\"(\" r:R \")\" => P{D: $r.D + 1}) / (w:W => $w) / (\"x\" => P{D: 0})\nrule W P = \"[\" r:R \"]\" => P{D: $r.D + 1}\n", parens},
		{"prefix operator", "rule main int = t:E $$ => $t\nrule E int = #operators {\n    operand \"x\" => 0\n    level { prefix \"-\" => $rhs + 1 }\n}\n",
			func(n int) string { return strings.Repeat("-", n) + "x" }},
		{"right infix operator", "rule main int = t:E $$ => $t\nrule E int = #operators {\n    operand \"x\" => 0\n    level { infix right \"^\" => $lhs + $rhs + 1 }\n}\n",
			func(n int) string { return strings.Repeat("x^", n) + "x" }},
		{"operand in parens", "rule main int = t:E $$ => $t\nrule E int = #operators {\n    operand \"x\" => 0\n    operand \"(\" e:E \")\" => $e + 1\n    operand w:W => $w\n    level { infix left \"+\" => $lhs + $rhs + 1 }\n}\nrule W int = \"[\" e:E \"]\" => $e + 1\n",
			wrapped("+x)")},
		{"atomic paren", "type Out = { T node[string] }\nrule main Out = t:R #atomic $$ => Out{T: $t}\nrule R = \"(\" r:R \")\" / \"x\"\n",
			func(n int) string { return strings.Repeat("(", n) + "x" + strings.Repeat(")", n) }},
	}
	var cases []codegentest.Case
	for _, c := range nests {
		var inputs []string
		for n := limits.DefaultMaxDepth - 2; n <= limits.DefaultMaxDepth; n++ {
			inputs = append(inputs, c.nest(n))
		}
		parse := codegentest.Reference(t, c.src, check.Options{})
		for i, in := range inputs[:len(inputs)-1] {
			if _, err := parse(in, false, false, 0, nil); err != nil {
				t.Errorf("%s: the engine fails nesting %d of %d: %v", c.name, i+1, len(inputs), err)
			}
		}
		var le *sxirruntime.LimitError
		if _, err := parse(inputs[len(inputs)-1], false, false, 0, nil); !errors.As(err, &le) || le.Kind != sxirruntime.LimitDepth {
			t.Errorf("%s: the engine ends the greatest nesting with %v; want LimitDepth", c.name, err)
		}
		cases = append(cases, codegentest.Case{Name: c.name, Src: c.src, Inputs: inputs})
	}
	if t.Failed() {
		return
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	codegentest.GeneratedParsersCorpus(t, goBin, cases, common.GenOptions{})
	codegentest.GeneratedTypesCorpus(t, goBin, cases, common.GenOptions{})
	codegentest.GeneratedTypesCorpusTyped(t, goBin, cases, common.GenOptions{Opt: map[string]int{"typed-lowering": 1}}, common.GenOptions{})
	node := tooltest.RequireNode(t)
	codegentest.TSParsersCorpus(t, node, cases, common.GenOptions{})
}

// TestGeneratedNestingLimitCallMutants is the negative control of the typed-lowering run of
// TestGeneratedNestingLimitCall: resumable forms whose frames give their locals the Exec IR printer's
// types only, which have no Go type for the values of static types, must fail it.
func TestGeneratedNestingLimitCallMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	edit := mutanttest.Edit{File: "internal/backend/codegen/golang/print/deep.go",
		Old: "\tt.Type = func(x code.Type) string { return p.varType(l.Module, x) }\n", New: ""}
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, filepath.FromSlash(edit.File))
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	text, err := edit.Apply(string(src))
	if err != nil {
		t.Fatal(err)
	}
	const run = "^TestGeneratedNestingLimitCall$"
	b := mutanttest.NewBatch(t, "", append(os.Environ(), "GOFLAGS=-trimpath -tags=sxir_long"), nil,
		[]mutanttest.Mutant{{Replace: map[string]string{file: text}, Pkgs: []string{"."}, Run: run}})
	out, err := b.Test(0)
	if err == nil {
		t.Fatalf("the tests passed with frames that leave out the static types of their locals:\n%s", out)
	}
	if !strings.Contains(string(out), "--- FAIL: "+strings.Trim(run, "^$")) {
		t.Fatalf("the tests failed for another reason than a failing test:\n%s", out)
	}
}
