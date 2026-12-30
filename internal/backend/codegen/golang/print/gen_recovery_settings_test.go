package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// TestGeneratedRecoveryPassesNodeSettings checks the passes of the parsers with every setting of
// nodeSettings on, as TestGeneratedRecoveryPasses does without them: the ends of rules and the returned
// operators are in the rows of the strict and the insertion program too, and the recovery pass settles its
// operators anew. Besides the grammars of the passes it runs the one whose rows are shared, and an Operators
// Rule that recovers in operators that are then not applied.
func TestGeneratedRecoveryPassesNodeSettings(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	ops := codegentest.OperatorLineStateCases()[1]
	if !strings.Contains(ops.Src, "#recover") {
		t.Fatalf("the case %q does not recover", ops.Name)
	}
	cases := append(passCases(t)[:12], sharedRowsCase, passCase{ops.Name, ops.Src, "main", ops.Inputs, passModes})
	for _, m := range generatedPassMismatches(t, "go", codegentest.LibCopy(), cases, nodeSettings) {
		t.Error(m)
	}
	// The settings are in effect in the parser.
	g, err := compiletest.Parse(ops.Src)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, nodeSettings(common.GenOptions{Package: "g", Start: "main"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"].End = ", returnedForm} {
		if !strings.Contains(string(code), want) {
			t.Errorf("the parser with the settings has no %q", want)
		}
	}
}
