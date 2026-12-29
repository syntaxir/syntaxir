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

// TestStackSequenceMutantsFail is the negative control of TestStacksCountOneCallAsMany: with stacks cut
// without a record of what they held, the test fails for every stack that a case lists.
func TestStackSequenceMutantsFail(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	edit := mutanttest.Edit{File: "internal/runtime/state/budget_peaks.go",
		Old: "\t*peak = max(*peak, len(s))\n\treturn s[:n]", New: "\treturn s[:n]"}
	const test = "TestStacksCountOneCallAsMany"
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
		t.Fatalf("%s passes with stacks cut without a record:\n%s", test, out)
	}
	for _, c := range append(codegentest.StackSequenceCases(), codegentest.StackSameCases()...) {
		for _, s := range c.Stacks {
			if !strings.Contains(string(out), " "+s+" holds 0 after one call") {
				t.Errorf("the test does not fail for %s holding nothing:\n%s", s, out)
			}
		}
	}
}
