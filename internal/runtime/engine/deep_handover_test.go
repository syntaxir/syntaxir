package engine

import (
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// deepHandoverStack is the maximum goroutine stack of TestDeepHandoverNesting: far smaller than the
// host recursion of the default nesting limit needs on the recursive backends, whose frames take
// hundreds of bytes per level.
const deepHandoverStack = 4 << 20

// deepHandoverCases are grammars whose calls nest as deep as their inputs, through each place where a
// host-recursive backend hands the parse to the iterative VM: the body of a recursive rule called with
// captures (Call) and without (InvokePlain), and a level of an Operators Rule, through a prefix and a
// right-associative infix operator, and a call of the rule of an Operators Rule from its operand. nest returns the input that nests n levels.
var deepHandoverCases = []struct {
	name, src string
	nest      func(n int) string
}{
	{"captured paren", "rule main = R $$\nrule R = \"(\" r:R \")\" / \"x\"\n",
		func(n int) string { return strings.Repeat("(", n) + "x" + strings.Repeat(")", n) }},
	{"plain paren", "rule main = R $$\nrule R = \"(\" R \")\" / \"x\"\n",
		func(n int) string { return strings.Repeat("(", n) + "x" + strings.Repeat(")", n) }},
	{"prefix operator", "rule main = E $$\nrule E = #operators {\n    operand \"x\"\n    level { prefix \"-\" }\n}\n",
		func(n int) string { return strings.Repeat("-", n) + "x" }},
	{"right infix operator", "rule main = E $$\nrule E = #operators {\n    operand \"x\"\n    level { infix right \"^\" }\n}\n",
		func(n int) string { return strings.Repeat("x^", n) + "x" }},
	{"operand in parens", "rule main = E $$\nrule E = #operators {\n    operand \"x\" / \"(\" E \")\"\n    level { infix left \"+\" }\n}\n",
		// Each parenthesis nests a call of E and its level, and main, the outermost E and its level
		// nest three more, so n/2-1 parentheses end below the limit at n = DefaultMaxDepth-2 and past
		// it at n = DefaultMaxDepth.
		func(n int) string { return strings.Repeat("(", n/2-1) + "x" + strings.Repeat("+x)", n/2-1) }},
}

// deepOutcome describes the result of a parse for comparison across backends: the end of the tree,
// or the error, with the kind of a limit error.
func deepOutcome(n value.Node, err error) string {
	var le *runtime.LimitError
	switch {
	case errors.As(err, &le):
		return fmt.Sprintf("limit %d", le.Kind)
	case err != nil:
		return "error " + err.Error()
	}
	return fmt.Sprintf("ok %d", n.End())
}

// TestDeepHandoverNesting parses inputs that nest up to the default nesting limit and past it with
// the recursive VM, under a goroutine stack that its host recursion of those levels would exceed,
// whole and as a Document: past the threshold the recursive VM runs bodies and Operators Rule levels on
// the iterative VM's heap stack, so it reaches the limit with the result of the iterative VM, which
// never nests on the host, and stops one level past it with the same LimitDepth error.
func TestDeepHandoverNesting(t *testing.T) {
	if testing.Short() {
		t.Skip("parses inputs that nest to the default limit")
	}
	prev := debug.SetMaxStack(deepHandoverStack)
	defer debug.SetMaxStack(prev)
	for _, c := range deepHandoverCases {
		prog := mustCompile(t, c.src)
		var outcomes []string
		for n := DefaultMaxDepth - 2; n <= DefaultMaxDepth; n++ {
			in := c.nest(n)
			want := deepOutcome(prog.ParseWith("main", in, ParseOptions{Expectations: true, Backend: BytecodeIterative}))
			outcomes = append(outcomes, want)
			if got := deepOutcome(prog.ParseWith("main", in, ParseOptions{Expectations: true, Backend: Bytecode})); got != want {
				t.Errorf("%s, nesting %d: recursive VM %s, iterative VM %s", c.name, n, got, want)
			}
			o := ParseOptions{Expectations: true, Backend: Bytecode}
			doc, err := prog.NewDocumentWith("main", in, o)
			if err != nil {
				t.Fatal(err)
			}
			if got := deepOutcome(doc.ParseWith(o)); got != want {
				t.Errorf("%s, nesting %d: recursive VM Document %s, iterative VM %s", c.name, n, got, want)
			}
		}
		if !strings.HasPrefix(outcomes[0], "ok") || outcomes[len(outcomes)-1] != fmt.Sprintf("limit %d", runtime.LimitDepth) {
			t.Errorf("%s: the nestings around the limit end %v; want a result below it and LimitDepth past it", c.name, outcomes)
		}
	}
}
