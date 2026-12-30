//go:build sxir_long

package common_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// recoveredMutants each give a recovered value a wrong field or a wrong range in a struct: the engine's fields
// of a missing token, in MissingNode or EnterMissingScope of internal/runtime/state/missing_token.go and in
// the literal that the closure builder passes to it, and the ranges of the reference model, in
// internal/ir/code/exec/ref/action.go.
var recoveredMutants = []struct{ name, file, fn, old, new string }{
	{"expected holds the message", "internal/runtime/state/missing_token.go", "MissingNode", `{Name: "expected", Value: expected}`, `{Name: "expected", Value: p.RecoveryErrorText(e)}`},
	{"expected is quoted", "internal/runtime/state/missing_token.go", "MissingNode", `{Name: "expected", Value: expected}`, `{Name: "expected", Value: "\"" + expected + "\""}`},
	{"expected is the spelling in the grammar", "internal/backend/closure/build.go", "node", "n.Lit.Text, want, own)",
		`fmt.Sprintf("%+q", n.Lit.Text)[1:len(fmt.Sprintf("%+q", n.Lit.Text))-1], want, own)`},
	{"message holds the literal", "internal/runtime/state/missing_token.go", "MissingNode", `{Name: "message", Value: p.RecoveryErrorText(e)}`, `{Name: "message", Value: expected}`},
	{"message has no position", "internal/runtime/state/missing_token.go", "MissingNode", `{Name: "message", Value: p.RecoveryErrorText(e)}`, `{Name: "message", Value: e.Message()}`},
	{"message ignores @error", "internal/runtime/state/missing_token.go", "EnterMissingScope", "if p.Expectations && prev == 0 {", "if false {"},
	{"a recovered field does not cover", "internal/ir/code/exec/ref/action.go", "structRange", " && x.Kind != KError {", " {"},
	{"a recovered element has the range of the rule", "internal/ir/code/exec/ref/action.go", "nodeRange", "case KNode, KError:", "case KNode:"},
	{"a recovered value encodes no message", "internal/ir/code/exec/ref/action.go", "plain", `"error": v.Fields["message"].S}`, `"error": ""}`},
}

// TestRecoveredValueMutants is the proof that TestActionFixedReference holds the fields expected and message of a
// missing token and the ranges of structs that hold a recovered value, in the engine and in the reference model:
// with a source overlay of each mutant, it fails.
func TestRecoveredValueMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	root := codegentest.ModuleRoot()
	for _, m := range recoveredMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(root, filepath.FromSlash(m.file))
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			mutated, ok := codegentest.MutateFunc(string(src), m.fn, m.old, m.new)
			if !ok {
				t.Fatalf("%s has no %s with %q", m.file, m.fn, m.old)
			}
			dir := t.TempDir()
			file := filepath.Join(dir, filepath.Base(path))
			if err := os.WriteFile(file, []byte(mutated), 0o644); err != nil {
				t.Fatal(err)
			}
			overlay, _ := json.Marshal(map[string]map[string]string{"Replace": {path: file}})
			overlayFile := filepath.Join(dir, "overlay.json")
			if err := os.WriteFile(overlayFile, overlay, 0o644); err != nil {
				t.Fatal(err)
			}
			// -vet=off: the verdict reads what the tests report, and vet would only analyze the mutated code again.
			cmd := childexec.Command("go", "test", "-count=1", "-vet=off", "-overlay", overlayFile, "-run", "^TestActionFixedReference$", "./internal/backend/codegen/common")
			cmd.Dir = root
			cmd.Env = append(os.Environ(), childexec.ModuleGoFlags())
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("TestActionFixedReference passes with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestActionFixedReference") {
				t.Fatalf("the mutant %q fails no reference comparison:\n%s", m.name, out)
			}
		})
	}
}
