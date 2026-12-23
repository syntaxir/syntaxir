//go:build sxir_long

package common_test

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// TestGeneratedNestingLimitCall checks that the nesting limit stops a parse at the same call on every
// backend: generated Go parsers, untyped and typed, and generated TypeScript parsers give the engine's
// result for inputs that nest one call apart around the default limit, through each place where a
// parse runs past the depth at which the generated Go parser leaves the Go stack: the body of a
// recursive rule called with captures and without, and a level of an Operators Rule, through a prefix
// and a right-associative infix operator and a call of the rule from its operand. The engine must
// complete the least nesting and stop at the greatest with LimitDepth, so that the inputs straddle the
// limit. The start rule takes the text of the nesting, so that the results, which the comparison
// encodes, do not nest as deep as the calls.
func TestGeneratedNestingLimitCall(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedNestingLimitCall)
}

func testGeneratedNestingLimitCall(t *testing.T) {
	nests := []struct {
		name, src string
		nest      func(n int) string
	}{
		{"captured paren", "type Out = { T node[string] }\nrule main Out = t:R #atomic $$ => Out{T: $t}\nrule R = \"(\" r:R \")\" / \"x\"\n",
			func(n int) string { return strings.Repeat("(", n) + "x" + strings.Repeat(")", n) }},
		{"plain paren", "type Out = { T node[string] }\nrule main Out = t:R #atomic $$ => Out{T: $t}\nrule R = \"(\" R \")\" / \"x\"\n",
			func(n int) string { return strings.Repeat("(", n) + "x" + strings.Repeat(")", n) }},
		{"prefix operator", "type Out = { T node[string] }\nrule main Out = t:E #atomic $$ => Out{T: $t}\nrule E = #operators {\n    operand \"x\"\n    level { prefix \"-\" }\n}\n",
			func(n int) string { return strings.Repeat("-", n) + "x" }},
		{"right infix operator", "type Out = { T node[string] }\nrule main Out = t:E #atomic $$ => Out{T: $t}\nrule E = #operators {\n    operand \"x\"\n    level { infix right \"^\" }\n}\n",
			func(n int) string { return strings.Repeat("x^", n) + "x" }},
		// Each parenthesis nests a call of E and of its level, so the nestings n step by two calls.
		{"operand in parens", "type Out = { T node[string] }\nrule main Out = t:E #atomic $$ => Out{T: $t}\nrule E = #operators {\n    operand \"x\" / \"(\" E \")\"\n    level { infix left \"+\" }\n}\n",
			func(n int) string { return strings.Repeat("(", n/2-1) + "x" + strings.Repeat("+x)", n/2-1) }},
	}
	var cases []codegentest.Case
	for _, c := range nests {
		var inputs []string
		for n := limits.DefaultMaxDepth - 2; n <= limits.DefaultMaxDepth; n++ {
			inputs = append(inputs, c.nest(n))
		}
		parse := codegentest.Reference(t, c.src, check.Options{})
		if _, err := parse(inputs[0], false, false, 0, nil); err != nil {
			t.Errorf("%s: the engine fails the least nesting: %v", c.name, err)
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
	node := tooltest.RequireNode(t)
	codegentest.TSParsersCorpus(t, node, cases, common.GenOptions{})
}
