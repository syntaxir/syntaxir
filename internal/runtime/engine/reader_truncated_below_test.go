//go:build !sxir_budget_controls_reference

package engine

import (
	"slices"
	"testing"
)

// readerTruncatedBelowForms are grammars in which a later alternative of a choice examines, at the
// choice's start below the window, a character that the end of the input cuts short: the units that
// the anchor of the choice keeps reach the end of the input before they make a whole character.
var readerTruncatedBelowForms = []struct {
	name, src string
	inputs    []string
}{
	{"class", "rule main = \"a\" r\nrule r = (xs:([^q] #repeat(0, 3)) &{ false }) / [q]",
		[]string{"a\xE2\x82", "a\xE2\x82\xE2", "a\xF0\x9F\x98", "a\xF0\x9F", "a\xE2\x82\xAC"}},
	{"literal", "rule main = \"a\" r\nrule r = (xs:([^q] #repeat(0, 3)) &{ false }) / \"q\"",
		[]string{"a\xE2\x82", "a\xF0\x9F\x98"}},
	{"longer literal", "rule main = \"a\" r\nrule r = (xs:([^q] #repeat(0, 3)) &{ false }) / \"q\" \"r\" / \"qrs\"",
		[]string{"a\xE2\x82", "a\xF0"}},
}

// TestReaderTruncatedCharacterBelowWindow checks that a reader parse decodes a character that the end
// of the input cuts short below its window as the string parse decodes it, as an invalid character,
// and does not end with the error of invalid bytecode.
func TestReaderTruncatedCharacterBelowWindow(t *testing.T) {
	t.Parallel()
	for _, c := range readerTruncatedBelowForms {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			prog, _ := compileReaderCommits(t, c.src, 1)
			readerVariants(t, func(t *testing.T, o ParseOptions) {
				// On a VM, which runs commit points, the first input reaches one past the choice's start.
				if o.Backend != Closure {
					var commits []int
					oc := o
					oc.Tune.Commits = &commits
					if _, err := prog.parseShape(readerShapes[0], c.inputs[0], oc); err == nil || len(commits) == 0 || slices.Max(commits) <= 1 {
						t.Fatalf("input %q: commit points %v, error %v: want a commit point past offset 1 and an error", c.inputs[0], commits, err)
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
