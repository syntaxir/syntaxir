//go:build !sxir_budget_controls_reference

package engine

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestRecoverySharingReaderAnchors checks the prune of the strict memo in the recovery pass of a
// reader parse, which commits too: the entries at the positions of anchors move into the anchors,
// where a later alternative of a choice finds them below the commit point. The recovery pass
// answers both calls of r at the start from the strict memo, so its own memo holds no entry for r
// there; after the first alternative commits and fails, the second calls r at the start again,
// below the commit point. Every reader parse gives what the string parse gives, in value, errors,
// units, evaluations and memo hits, and the mutant that drops the strict entries at the anchors
// too (ShareAnchorDrop) changes some parse.
func TestRecoverySharingReaderAnchors(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, "rule main = r? r? (\"a\" xs:item* \"!\" / r \"z\") (#missing \";\")?\nrule r = z \"y\"\nrule z = \"z\"\nrule item = [a-z]", 1, "guards", "trivia-guards", "dispatch")
	inputs := []string{"a" + strings.Repeat("x", 3000) + "?", "zy" + "a" + strings.Repeat("x", 3000) + "?"}
	caught := 0
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		for _, u := range []input.PositionUnit{input.Bytes, input.CodePoints} {
			o := ParseOptions{Backend: b, Unit: u, MissingTokens: 8}
			for _, in := range inputs {
				checkReaderMatchesString(t, prog, in, o)
				if readerDiffers(prog, in, o) {
					t.Errorf("%s/%s, input of %d units: the reader parse differs from the string parse", b, u, len(in))
				}
				mut := o
				mut.Tune.ShareMut = state.ShareAnchorDrop
				if readerDiffers(prog, in, mut) {
					caught++
				}
			}
		}
	}
	if caught == 0 {
		t.Error("no reader parse tells the mutant dropping the strict entries at the anchors")
	}
}
