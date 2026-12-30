package engine_test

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

// processActionTests returns the tests that TestProcessActionTestsKillArithmeticMutants runs with each mutant. Their run
// without one takes as long as a mutant and is in the long tier; the default tier runs them in their own package.
func processActionTests() *mutanttest.Tests {
	return &mutanttest.Tests{Dir: codegentest.ModuleRoot(), Env: append(os.Environ(), childexec.ModuleGoFlags()), Pkg: "./internal/backend/codegen/common",
		Names: []string{"TestActionReferenceEvaluator"}, CheckedBy: "TestProcessActionTestsPassWithoutMutant"}
}

// TestProcessActionTestsKillArithmeticMutants holds the tests that run in the process, with no generated
// parser to build, to the arithmetic of the engine: with a source overlay that floors the remainder
// or the quotient, the reference evaluator disagrees with the engine on a generated action expression of a default
// build. The few seeds that a build of generated parsers runs did not reach these.
func TestProcessActionTestsKillArithmeticMutants(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	tests := processActionTests()
	for _, m := range []struct{ name, old, new string }{
		{"the remainder floors", "any(l.(int) % r.(int))", "any(func() int { m := l.(int) % r.(int); if m != 0 && (m < 0) != (r.(int) < 0) { m += r.(int) }; return m }())"},
		{"the quotient floors", "any(l.(int) / r.(int))", "any(func() int { q := l.(int) / r.(int); if (l.(int)%r.(int) != 0) && ((l.(int) < 0) != (r.(int) < 0)) { q-- }; return q }())"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			path, src := mutanttest.Source(t, "internal/runtime/state/action_exec.go")
			mutated, ok := codegentest.MutateFunc(string(src), "actionBinary", m.old, m.new)
			if !ok {
				t.Fatalf("no %q in actionBinary", m.old)
			}
			dir := t.TempDir()
			file := filepath.Join(dir, "action_exec.go")
			if err := os.WriteFile(file, []byte(mutated), 0o644); err != nil {
				t.Fatal(err)
			}
			overlay, _ := json.Marshal(map[string]map[string]string{"Replace": {path: file}})
			overlayFile := filepath.Join(dir, "overlay.json")
			if err := os.WriteFile(overlayFile, overlay, 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := tests.Mutated(t, overlayFile).CombinedOutput()
			if err == nil || !strings.Contains(string(out), "--- FAIL: TestActionReferenceEvaluator") {
				t.Fatalf("TestActionReferenceEvaluator does not fail with the mutant %q (%v):\n%.2000s", m.name, err, out)
			}
		})
	}
}
