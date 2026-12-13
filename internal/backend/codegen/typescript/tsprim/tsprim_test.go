package tsprim

import (
	"testing"

	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/flow"
)

// TwoResults names the primitives of the Exec stage that the passes and the printer read, not the
// Flow operations they were lowered from. resumeTake has two results, a count and whether it is
// positive, that the printer forms on its own; a TypeScript table, a Node one, calls no resumeNext.
func TestTwoResultsNamesPrimitives(t *testing.T) {
	for _, name := range []string{prim.OpMatchLit, prim.OpCallRule, prim.OpCallOutline} {
		if !TwoResults(name) {
			t.Errorf("TwoResults(%s) = false, want true", name)
		}
	}
	for _, name := range []string{flow.OpMatchLit, flow.OpCallRule, prim.OpStep, prim.OpUnisolate, prim.OpResumeTake, prim.OpResumeNext} {
		if TwoResults(name) {
			t.Errorf("TwoResults(%s) = true, want false", name)
		}
	}
}
