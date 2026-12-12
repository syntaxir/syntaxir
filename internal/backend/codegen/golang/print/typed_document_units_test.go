package print_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestTypedDocumentBatchUnits compares the compute units of the parses from scratch of a typed parser
// with Documents with the engine's. Its plain rules (sp, name) have a function that a Document's call
// enters through DocumentCall, which counts the unit of the call, and that every other call enters
// directly, which must count it too: a typed parse that left it out would count fewer units than the
// engine and pass a compute limit that the engine's parse exceeds.
func TestTypedDocumentBatchUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := []codegentest.Case{{
		Name: "plain rules in a typed Document",
		Src: `@start
rule main = (stmt ";")* $$
rule stmt = ("let" sp name "=" expr) #recover(skip=[^;]*)
rule name = [a-z]+ #atomic
rule expr = expr "+" term / term
rule term = [0-9]+ #atomic / "(" expr ")"
rule sp = " "*
`,
		Inputs: []string{"", "let a=1;", "let a=1;let b=(2+3)+4;", "let  =1;let b=(2+;"},
	}}
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{Document: true}, nil) {
		t.Error(m)
	}
}
