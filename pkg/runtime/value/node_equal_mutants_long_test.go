//go:build sxir_long

package value_test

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

// TestEqualMutants is the proof that TestEqualComparesEachAspect holds the aspects that value.Equal
// compares: with Equal blind to one of them, it fails.
func TestEqualMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, "pkg/runtime/value")
	abs, src := mutanttest.Source(t, "pkg/runtime/value/node_equal.go")
	for _, m := range []struct{ name, old, new string }{
		{"field names", "if f.Name != g.Name || !e.scalar(a, f.Value, b, g.Value) {", "if !e.scalar(a, f.Value, b, g.Value) {"},
		{"elements", "e.push(x, e.elems[i])", "_, _ = x, i"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			if strings.Count(string(src), m.old) != 1 {
				t.Fatalf("node_equal.go has %q %d times, want once", m.old, strings.Count(string(src), m.old))
			}
			dir := t.TempDir()
			mutated := filepath.Join(dir, "node_equal.go")
			if err := os.WriteFile(mutated, []byte(strings.Replace(string(src), m.old, m.new, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			overlay, err := json.Marshal(map[string]map[string]string{"Replace": {abs: mutated}})
			if err != nil {
				t.Fatal(err)
			}
			overlayFile := filepath.Join(dir, "overlay.json")
			if err := os.WriteFile(overlayFile, overlay, 0o644); err != nil {
				t.Fatal(err)
			}
			// -vet=off: the verdict reads what the test reports, and vet would only analyze the mutated code again.
			cmd := childexec.Command("go", "test", "-overlay="+overlayFile, "-count=1", "-vet=off", "-run", "^TestEqualComparesEachAspect$", "./pkg/runtime/value")
			cmd.Dir = codegentest.ModuleRoot()
			cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOWORK=off", "GOFLAGS=-trimpath")
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("TestEqualComparesEachAspect passes with Equal blind to %s:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestEqualComparesEachAspect") {
				t.Fatalf("Equal blind to %s fails no aspect test:\n%s", m.name, out)
			}
		})
	}
}
