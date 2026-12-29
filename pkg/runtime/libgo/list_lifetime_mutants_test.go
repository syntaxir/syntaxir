package libgo_test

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

// TestListLifetimeMutants is the proof that TestChunkedKeepsOnlyItsElements and
// TestTypedWalkFreesDroppedElements hold the lifetimes of the elements of a list: with leaves that share
// the array of the elements they are cut from, each fails.
func TestListLifetimeMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	edit := mutanttest.Edit{
		File: "pkg/runtime/value/impl/chunked.go",
		Old:  "elems: append(append(make([]S, 0, n), a...), b...)",
		New:  "elems: append(a[:len(a):len(a)], b...)",
	}
	abs, src := mutanttest.Source(t, edit.File)
	text, err := edit.Apply(string(src))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mutated := filepath.Join(dir, "chunked.go")
	if err := os.WriteFile(mutated, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	replace, err := json.Marshal(map[string]map[string]string{"Replace": {abs: mutated}})
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlay, replace, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, m := range []struct{ pkg, test string }{
		{"./pkg/runtime/value/impl", "TestChunkedKeepsOnlyItsElements"},
		{"./pkg/runtime/libgo", "TestTypedWalkFreesDroppedElements"},
	} {
		t.Run(m.test, func(t *testing.T) {
			t.Parallel()
			// -vet=off: the verdict reads what the test reports, and vet would only analyze the mutated code again.
			cmd := childexec.Command("go", "test", "-overlay="+overlay, "-count=1", "-vet=off", "-run", "^"+m.test+"$", m.pkg)
			cmd.Dir = codegentest.ModuleRoot()
			cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOWORK=off", "GOFLAGS=-trimpath")
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("%s passes with leaves that share an array:\n%s", m.test, out)
			}
			if !strings.Contains(string(out), "--- FAIL: "+m.test) {
				t.Fatalf("leaves that share an array fail %s without a verdict:\n%s", m.test, out)
			}
		})
	}
}
