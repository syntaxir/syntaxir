//go:build sxir_long && !sxir_budget_controls_reference

package document_test

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestDocumentRunChargeMutants is the proof that TestDocumentRunsChargedCoverRetained needs each term of the
// charge for run records: with an engine that leaves one out, it fails.
func TestDocumentRunChargeMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	const file = "internal/runtime/state/resume.go"
	mutants := []struct {
		name string
		edit mutanttest.Edit
	}{
		{"the elements of a run", mutanttest.Edit{File: file, Old: "p.runBytes += runElemBytes", New: "p.runBytes += 0"}},
		{"a stored record", mutanttest.Edit{File: file, Old: "n := runRecordBytes\n", New: "n := uint64(0)\n"}},
		{"the map entry of a new record", mutanttest.Edit{File: file, Old: "n += runEntryBytes", New: "n += 0"}},
	}
	var batch []mutanttest.Mutant
	for _, m := range mutants {
		path := filepath.Join(codegentest.ModuleRoot(), filepath.FromSlash(m.edit.File))
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		mutated, err := m.edit.Apply(string(src))
		if err != nil {
			t.Fatal(err)
		}
		batch = append(batch, mutanttest.Mutant{Replace: map[string]string{path: mutated}, Pkgs: []string{"./internal/runtime/document"}, Run: "^TestDocumentRunsChargedCoverRetained$"})
	}
	b := mutanttest.NewBatch(t, codegentest.ModuleRoot(), append(os.Environ(), childexec.ModuleGoFlags()), nil, batch)
	for i, m := range mutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			if out, err := b.Test(i); err == nil {
				t.Fatalf("the test passes without the charge of %s:\n%s", m.name, out)
			}
		})
	}
}
