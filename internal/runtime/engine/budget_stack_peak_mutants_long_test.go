//go:build sxir_long

package engine_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestStackPeakMutantsFail is the negative control of TestMemoryHoldsStacksAtTheirPeak: with the child
// stack counted at its capacity instead of the most it has held at once, the test fails.
func TestStackPeakMutantsFail(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	edit := mutanttest.Edit{File: "internal/runtime/state/budget_memory.go",
		Old: "notePeak(&k.kids, p.KidStack)*ptrBytes", New: "uint64(cap(p.KidStack))*ptrBytes"}
	const test = "TestMemoryHoldsStacksAtTheirPeak"
	file := filepath.Join(codegentest.ModuleRoot(), filepath.FromSlash(edit.File))
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	text, err := edit.Apply(string(src))
	if err != nil {
		t.Fatal(err)
	}
	// -vet=off (in the Batch): the verdict reads what the test reports.
	b := mutanttest.NewBatch(t, "", append(os.Environ(), "GOFLAGS=-trimpath"), nil,
		[]mutanttest.Mutant{{Replace: map[string]string{file: text}, Pkgs: []string{"."}, Run: "^" + test + "$"}})
	out, err := b.Test(0)
	if err == nil {
		t.Fatalf("%s passes with the child stack counted at its capacity:\n%s", test, out)
	}
	if !strings.Contains(string(out), "--- FAIL: "+test) {
		t.Fatalf("the tests failed for another reason than a failing test:\n%s", out)
	}
}
