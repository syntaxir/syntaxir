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
var recoveredMutants = []struct {
	name string
	edit mutanttest.Edit
}{
	{"expected holds the message", mutanttest.Edit{File: "internal/runtime/state/missing_token.go",
		Old: `{Name: "expected", Value: expected}`, New: `{Name: "expected", Value: p.RecoveryErrorText(e)}`}},
	{"expected is quoted", mutanttest.Edit{File: "internal/runtime/state/missing_token.go",
		Old: `{Name: "expected", Value: expected}`, New: `{Name: "expected", Value: "\"" + expected + "\""}`}},
	{"expected is the spelling in the grammar", mutanttest.Edit{File: "internal/backend/closure/build.go",
		Old: "n.Lit.Text, want, own)", New: `fmt.Sprintf("%+q", n.Lit.Text)[1:len(fmt.Sprintf("%+q", n.Lit.Text))-1], want, own)`}},
	{"message holds the literal", mutanttest.Edit{File: "internal/runtime/state/missing_token.go",
		Old: `{Name: "message", Value: p.RecoveryErrorText(e)}`, New: `{Name: "message", Value: expected}`}},
	{"message has no position", mutanttest.Edit{File: "internal/runtime/state/missing_token.go",
		Old: `{Name: "message", Value: p.RecoveryErrorText(e)}`, New: `{Name: "message", Value: e.Message()}`}},
	{"message ignores @error", mutanttest.Edit{File: "internal/runtime/state/missing_token.go",
		Old: "if p.Expectations && prev == 0 {", New: "if false {"}},
	{"a recovered field does not cover", mutanttest.Edit{File: "internal/ir/code/exec/ref/action.go",
		Old: " && x.Kind != KError {", New: " {"}},
	{"a recovered element has the range of the rule", mutanttest.Edit{File: "internal/ir/code/exec/ref/action.go",
		Old: "case KNode, KError:", New: "case KNode:"}},
	{"a recovered value encodes no message", mutanttest.Edit{File: "internal/ir/code/exec/ref/action.go",
		Old: `"error": v.Fields["message"].S}`, New: `"error": ""}`}},
}

// TestRecoveredValueMutants is the proof that TestActionFixedReference holds the fields expected and message of a
// missing token and the ranges of structs that hold a recovered value, in the engine and in the reference model:
// with a source overlay of each mutant, it fails.
func TestRecoveredValueMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	root := codegentest.ModuleRoot()
	tests := &mutanttest.Tests{Dir: root, Env: append(os.Environ(), childexec.ModuleGoFlags()), Pkg: "./internal/backend/codegen/common", Names: []string{"TestActionFixedReference"}}
	tests.Check(t)
	for _, m := range recoveredMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(root, filepath.FromSlash(m.edit.File))
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			mutated, err := m.edit.Apply(string(src))
			if err != nil {
				t.Fatal(err)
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
			out, err := tests.Mutated(t, overlayFile).CombinedOutput()
			if err == nil {
				t.Fatalf("TestActionFixedReference passes with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestActionFixedReference") {
				t.Fatalf("the mutant %q fails no reference comparison:\n%s", m.name, out)
			}
		})
	}
}
