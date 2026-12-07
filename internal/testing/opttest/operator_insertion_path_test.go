package opttest

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// TestOperatorInsertionPath pins the outcome of an Operators Rule whose operator may insert its text,
// settled at the end of "x*x" by the right operand of "*" and applied by the level around it, whose
// right operand inserts "x": the round there may not insert "+" again on that path, so with a cut
// before "+" the parse fails at 1:4, and without one it succeeds with both insertions. The levels of
// one evaluation share the settled outcome at a position only on the same insertion path, so every
// engine gives the result of evaluating each level.
func TestOperatorInsertionPath(t *testing.T) {
	t.Parallel()
	for _, cut := range []bool{true, false} {
		g, err := compiletest.Parse(codegentest.OperatorInsertionPathGrammar(cut))
		if err != nil {
			t.Fatal(err)
		}
		prog, err := entry.Compile(g, entry.Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			n, err := prog.ParseWith("", "x*x", engine.ParseOptions{Backend: b, MissingTokens: 8})
			res := codegentest.ResultJSON(n, err)
			switch {
			case cut && (n.IsValid() || err == nil || !strings.Contains(err.Error(), "1:4")):
				t.Errorf("cut, %v: %s, want a syntax error at 1:4", b, res)
			case !cut && !n.IsValid():
				t.Errorf("no cut, %v: %s, want a tree", b, res)
			case !cut && (strings.Count(n.String(), "error(") != 2 || !strings.Contains(n.String(), `"+"`)):
				t.Errorf("no cut, %v: %s, want the inserted \"+\" and \"x\"", b, n)
			}
		}
	}
}
