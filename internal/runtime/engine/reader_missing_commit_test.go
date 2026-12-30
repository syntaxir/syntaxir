//go:build !sxir_budget_controls_reference

package engine

import (
	"errors"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// readerMissingCommitForms are grammars whose reader parses insert #missing tokens on both sides of
// commit points that drop input. Under the limit 8 each first input passes a commit point beyond
// offset 2 and inserts inserts tokens, or, if inserts is negative, fails after it has taken its
// insertion off the path; with the limit limit, if not 0, it exhausts the limit of missing tokens
// instead.
var readerMissingCommitForms = []struct {
	name, src string
	inputs    []string
	inserts   int
	limit     int
}{
	// The literal after the commit site inserts at the end of the input, below which the window
	// has dropped everything but one unit.
	{"after the site", "rule main = \"q\" xs:item* \";\" #missing $$\nrule item = [a-z]",
		[]string{"qabcd", "q\nabcd", "qabcd;", "q"}, 1, 0},
	// One insertion is on the path before the first commit point and one is made after the last.
	{"before and after the site", "rule main = \"(\" #missing xs:item* \")\" #missing $$\nrule item = [a-z]",
		[]string{"abcd", "(abcd", "abcd)", ""}, 2, 1},
	// Each element may insert, on its own line, and the commit points lie between the insertions.
	{"in the elements", "rule main = xs:stmt* $$\nrule stmt = name \";\" #missing \"\\n\"?\nrule name = [a-z] [0-9]",
		[]string{"a1\nb2;\nc3\nd4", "a1;b2;c3;d4;", "a1b2c3d4"}, 3, 2},
	// The label names the insertion that is made after the commit points inside it.
	{"under a label", "rule main = \"q\" \"\\n\"? ((xs:item* \";\" #missing) @error(\"a statement\")) $$\nrule item = [a-z]",
		[]string{"q\nabcd", "qabcd;"}, 1, 0},
	// A later alternative fails at the start of the choice after an insertion and a commit point
	// inside the taken one, which takes the insertion off the path.
	{"taken off the path", "rule main = \"q\" (\"a\" \";\" #missing xs:(\"x\" #repeat(0, 3)) { false } / \"b\")",
		[]string{"qaxxx", "qa;xxx", "q\naxx"}, -1, 0},
}

// TestReaderInsertionAcrossCommit checks that a reader parse that inserts #missing tokens before and
// after commit points gives what the string parse gives on every backend: the value, the recovered
// errors with their lines and columns, the compute units, and the error of the limit of missing
// tokens where the limit is too low.
func TestReaderInsertionAcrossCommit(t *testing.T) {
	t.Parallel()
	for _, c := range readerMissingCommitForms {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			prog, _ := compileReaderCommits(t, c.src, 1)
			readerVariants(t, func(t *testing.T, o ParseOptions) {
				ins := o
				ins.MissingTokens = 8
				// The string parse of the first input inserts, so the comparison below is of parses
				// with insertions.
				n, err := prog.ParseWith("main", c.inputs[0], ins)
				var recovered value.SyntaxErrors
				var failure *value.SyntaxError
				switch {
				case c.inserts < 0:
					if n.IsValid() || !errors.As(err, &failure) {
						t.Fatalf("input %q: valid %v, %v: want a syntax error", c.inputs[0], n.IsValid(), err)
					}
				case !n.IsValid() || !errors.As(err, &recovered) || len(recovered) != c.inserts:
					t.Fatalf("input %q: valid %v, %v: want %d insertions", c.inputs[0], n.IsValid(), err, c.inserts)
				}
				// On a VM, which runs commit points, the reader parse of the first input reaches one
				// that drops input.
				if o.Backend != Closure {
					var commits []int
					oc := ins
					oc.Tune.Commits = &commits
					if _, err := prog.parseShape(readerShapes[0], c.inputs[0], oc); len(commits) == 0 || slices.Max(commits) <= 2 {
						t.Fatalf("input %q: commit points %v, %v: want a commit point past offset 2", c.inputs[0], commits, err)
					}
				}
				for _, in := range c.inputs {
					checkReaderMatchesString(t, prog, in, ins)
					checkReaderMatchesStringRecording(t, prog, in, ins, false)
				}
				if c.limit > 0 {
					low := o
					low.MissingTokens = c.limit
					var exceeded *state.MissingLimitStop
					var se *value.SyntaxError
					if _, err := prog.ParseWith("main", c.inputs[0], withLimitStop(low, &exceeded)); exceeded == nil || !errors.As(err, &se) {
						t.Fatalf("input %q, limit %d: %v: want a stop at the limit of missing tokens, and the strict error", c.inputs[0], c.limit, err)
					}
					checkReaderMatchesString(t, prog, c.inputs[0], low)
				}
			})
		})
	}
}
