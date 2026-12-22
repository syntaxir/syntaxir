//go:build !sxir_budget_controls_reference

package engine

import (
	"slices"
	"testing"
)

// readerFarAnchorForms are grammars in which a failure becomes the farthest at the start of an
// expression that a commit point has passed, while the anchor of the expression is held, and the
// anchor is released before the parse makes its error: a later alternative of a choice in the frame
// of a committed call fails at the choice's start, and the call returns. The error must have the line
// and column that the string parse gives it. Only the forms without a label depend on the line and
// column that the release of the anchor keeps (keepFar). The three forms with an @error label do not:
// the parse has their line and column without keepFar, so they cover the label's path to the same
// error and do not pin the released anchor.
var readerFarAnchorForms = []struct {
	name, src string
	inputs    []string
}{
	{"choice in a called rule", "rule main = p\nrule p = \"q\" (\"a\" xs:(\"x\" #repeat(0, 2)) { false } / \"b\")",
		[]string{"qaxx", "qax"}},
	{"choice in a called rule after a line", "rule main = \"z\" \"\\n\"? p\nrule p = \"q\" (\"a\" xs:(\"x\" #repeat(0, 3)) { false } / \"b\")",
		[]string{"z\nqaxxx", "zqaxxx", "zqaxx"}},
	{"choice at the start of a called rule", "rule main = \"a\" r\nrule r = (xs:(\"b\" #repeat(0, 3)) &{ false }) / \"q\"",
		[]string{"abbb", "abb"}},
	// Coverage of the label's own record, not of the released anchor.
	{"label on the later alternative", "rule main = \"a\" r\nrule r = (xs:(\"b\" #repeat(0, 3)) &{ false }) / (\"q\" @error(\"m\"))",
		[]string{"abbb", "abb"}},
	{"label around the choice", "rule main = \"a\" \"\\n\"? r\nrule r = ((\"c\" xs:(\"b\" #repeat(0, 3)) { false } / \"q\") @error(\"m\"))",
		[]string{"acbbb", "a\ncbbb"}},
	{"label around the body", "rule main = \"a\" \"\\n\"? r\nrule r = ((xs:(\"b\" #repeat(0, 3)) { false }) @error(\"m\"))",
		[]string{"abbb", "a\nbbb"}},
	// Pins the released anchor again.
	{"two frames", "rule main = \"a\" \"\\n\"? r\nrule r = \"c\" s\nrule s = (xs:(\"b\" #repeat(0, 3)) &{ false }) / \"q\"",
		[]string{"acbbb", "a\ncbbb"}},
}

// TestReaderFarthestAtReleasedAnchor checks that a reader parse reports a failure that became the
// farthest at a held anchor below its window with the line and column of the string parse, after the
// anchor is released.
func TestReaderFarthestAtReleasedAnchor(t *testing.T) {
	t.Parallel()
	for _, c := range readerFarAnchorForms {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			prog, _ := compileReaderCommits(t, c.src, 1)
			readerVariants(t, func(t *testing.T, o ParseOptions) {
				// On a VM, which runs commit points, the first input reaches one that drops input.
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
					checkReaderMatchesStringRecording(t, prog, in, o, false)
				}
			})
		})
	}
}
