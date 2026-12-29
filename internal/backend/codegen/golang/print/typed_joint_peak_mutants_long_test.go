//go:build sxir_long

package print_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// jointPeakMutants each drop one of the two places from which the memory count knows the most bytes that the working
// stacks of a typed parse have held together: the record before a cut, and what a check finds on the stacks.
var jointPeakMutants = []struct {
	name string
	edit mutanttest.Edit
}{
	{"a cut of a scratch stack records nothing", mutanttest.Edit{File: "pkg/runtime/libgo/stack.go",
		Old: "\tp.noteStacks()\n\ts.vals = s.vals[:n]\n", New: "\ts.vals = s.vals[:n]\n"}},
	{"a check reads the recorded peak alone", mutanttest.Edit{File: "pkg/runtime/libgo/budget_memory.go",
		Old: "\t\tn += p.noteHeld()\n", New: "\t\tn += p.heldPeak\n"}},
}

// TestTypedJointPeakMutantsFail is the negative control of TestHeldStacksCountTogether of the library, which reads the
// mutants through an overlay, and of TestTypedStacksCountTogether, whose generated parsers use a changed copy of it.
func TestTypedJointPeakMutantsFail(t *testing.T) {
	codegentest.NeedsBudgetControls(t)
	var files []string
	for _, m := range jointPeakMutants {
		files = append(files, m.edit.File)
	}
	mutanttest.SkipUnlessChanged(t, files...)
	batch := make([]mutanttest.Mutant, len(jointPeakMutants))
	for i, m := range jointPeakMutants {
		file := filepath.Join(codegentest.ModuleRoot(), filepath.FromSlash(m.edit.File))
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		out, err := m.edit.Apply(string(src))
		if err != nil {
			t.Fatal(err)
		}
		batch[i] = mutanttest.Mutant{Replace: map[string]string{file: out}, Pkgs: []string{"syntaxir.dev/sxir/pkg/runtime/libgo"}, Run: "^TestHeldStacksCountTogether$"}
	}
	b := mutanttest.NewBatch(t, "", append(os.Environ(), childexec.ModuleGoFlags()), nil, batch)
	unit, generated := regexp.MustCompile(`(?m)^--- FAIL: TestHeldStacksCountTogether`), regexp.MustCompile(`(?m)^--- FAIL: Test(Held|Stops) `)
	for i, m := range jointPeakMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			if out, err := b.Test(i); err == nil || !unit.Match(out) {
				t.Errorf("the test of the library does not fail (%v):\n%s", err, out)
			}
			caught := false
			for _, failure := range heldFailures(t, func(name, src string) string {
				if name != filepath.Base(m.edit.File) {
					return src
				}
				out, err := m.edit.Apply(src)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}) {
				if !generated.MatchString(failure) {
					t.Errorf("a generated parser failed for another reason than its test:\n%s", failure)
				}
				caught = true
			}
			if !caught {
				t.Error("the tests of the generated parsers pass with the mutant")
			}
		})
	}
}
