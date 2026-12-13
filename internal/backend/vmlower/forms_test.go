package vmlower

import (
	"testing"

	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/middleend/flowpass"
)

// TestGoFormsHaveNoInstruction checks that the forms of the Flow passes that compare the input in place
// reach no Flow body of the bytecode: its target has none of them (flowpass.Bytecode), and the selection
// has no instruction for their operations, so a module that had one would fail to compile instead of
// running a different parse.
func TestGoFormsHaveNoInstruction(t *testing.T) {
	if flowpass.Bytecode.InlineLiterals || flowpass.Bytecode.LiteralMisses {
		t.Errorf("the bytecode target has the form of in-place literals: %v", flowpass.Bytecode)
	}
	for _, op := range []string{flow.OpHasLit, flow.OpAdvanceLit, flow.OpUntrackedInPlace} {
		if _, ok := opIndex[op]; ok {
			t.Errorf("%s has a bytecode Flow instruction", op)
		}
	}
}
