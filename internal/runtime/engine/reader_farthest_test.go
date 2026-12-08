//go:build !sxir_budget_controls_reference

package engine

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/pkg/bytecode"
)

// readerFarthestForms are grammars whose commit points sit inside an expectation record of its own
// (a memoized or plain call, an @error label, a choice whose first alternative fails past the start
// of the next, a memoized call that a lookahead made first, nested labels): the farthest failure of
// the record around them lies below the commit point that they reach, and the error that the parse
// makes there must have its line and column as the string parse has them.
var readerFarthestForms = []struct {
	name, src string
	inputs    []string
}{
	{"call", "rule main = \"a\" \"b\"? \"c\" r { false }\nrule r = xs:(\"b\" #repeat(0, 3))",
		[]string{"acbbb", "acbb", "acb"}},
	{"label", "rule main = \"a\" \"b\"? \"c\" xs:((\"b\" #repeat(0, 3)) @error(\"m\")) { false }",
		[]string{"acbbb", "acbb"}},
	{"choice", "rule main = (\"a\" \"b\" \"x\")? \"a\" s { false }\nrule s = xs:(\"b\" #repeat(0, 3))",
		[]string{"abbb", "abb"}},
	{"memoized call", "rule main = \"a\" \"b\"? \"c\" &r r { false }\nrule r = xs:(\"b\" #repeat(0, 3))",
		[]string{"acbbb", "acbb", "acb"}},
	{"diagnostic", "rule main = \"a\" \"b\"? \"c\" xs:((\"b\" #repeat(0, 3)) @diagnostic(name=\"m\")) { false }",
		[]string{"acbbb", "acbb"}},
	{"nested labels", "rule main = \"a\" \"b\"? \"c\" ((\"d\"? xs:((\"b\" #repeat(0, 3)) @error(\"m\"))) @error(\"n\")) { false }",
		[]string{"acbbb", "acdbbb", "acbb"}},
}

// TestReaderFarthestBelowCommit checks that a reader parse whose commit points drop the input below
// the farthest failure of an enclosing expectation record still reports that failure with its line,
// column and expectations, as the string parse does.
func TestReaderFarthestBelowCommit(t *testing.T) {
	t.Parallel()
	for _, c := range readerFarthestForms {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			prog, m := compileReaderCommits(t, c.src, 1)
			ops, commits := moduleOps(m), 0
			for _, op := range []bytecode.FlowOp{bytecode.FlowCommit, bytecode.FlowCommitIf, bytecode.FlowCall, bytecode.FlowCallJump,
				bytecode.FlowCallIf, bytecode.FlowCallJumpIf, bytecode.FlowScanClassCommit, bytecode.FlowScanClassCommitIf} {
				commits += ops[op]
			}
			if commits == 0 {
				t.Fatalf("no commit point in the module\n%s", m.Disassemble())
			}
			readerVariants(t, func(t *testing.T, o ParseOptions) {
				// On a VM, which runs commit points, the first input reaches one past the farthest failure.
				if o.Backend != Closure {
					var commits []int
					oc := o
					oc.Tune.Commits = &commits
					if _, err := prog.parseShape(readerShapes[0], c.inputs[0], oc); err == nil || len(commits) == 0 || slices.Max(commits) <= 2 {
						t.Fatalf("input %q: commit points %v, error %v: want a commit point past offset 2 and an error", c.inputs[0], commits, err)
					}
				}
				for _, in := range c.inputs {
					checkReaderMatchesString(t, prog, in, o)
				}
			})
		})
	}
}
