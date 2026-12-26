//go:build sxir_long

package opttest

import (
	"os"
	"regexp"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestSkipStoreMutantsFail is the negative control of the skip-store tests (TestSkipStoresAtTheNestingLimit
// and its generated and TypeScript forms): a skip makes the memo effects of the calls it passes over,
// and the engine refuses a skip over a call of a memoized rule, so that the stored failures and the
// nesting of a later call match the build without guards. Each mutant drops one of these in one place:
// the engine's refusal of a memoized call, which the closure and the VMs share, and the generated Go
// lowering's keeping of the guard of an alternative without limit controls, which a parser built with
// -no-limits needs to store the same failures. The tests that compare each backend with the build
// without guards must fail on each mutant.
func TestSkipStoreMutantsFail(t *testing.T) {
	const (
		engines = "^TestSkipStoresAtTheNestingLimit$"
		goTests = "^TestSkipStoresAtTheNestingLimitGenerated$"
		goPrint = "syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	)
	type mutant struct {
		name string
		edit mutanttest.Edit
		pkgs []string
		run  string
	}
	mutants := []mutant{
		{"skip over a memoized call", mutanttest.Edit{File: "internal/runtime/state/call_ops.go",
			Old: "if r.Leader || p.memoized(r) {", New: "if r.Leader {"}, []string{"."}, engines},
		{"Go guard without the lowering's keep without limit controls", mutanttest.Edit{File: "internal/middleend/flowplan/dispatch.go",
			Old: "if a.Guard == nil || o.Guards == lowerdata.GuardsNone {", New: "if a.Guard == nil || o.Guards == lowerdata.GuardsNone || !o.Logical {"},
			[]string{goPrint}, goTests},
	}
	var files []string
	for _, m := range mutants {
		files = append(files, m.edit.File)
	}
	mutanttest.SkipUnlessChanged(t, files...)
	broken := make([]string, len(mutants))
	index := make([]int, len(mutants))
	var batch []mutanttest.Mutant
	for i, m := range mutants {
		file, src := mutanttest.Source(t, m.edit.File)
		edited, err := m.edit.Apply(string(src))
		if err != nil {
			broken[i] = err.Error()
			continue
		}
		index[i] = len(batch)
		batch = append(batch, mutanttest.Mutant{Replace: map[string]string{file: edited}, Pkgs: m.pkgs, Run: m.run})
	}
	b := mutanttest.NewBatch(t, "", append(os.Environ(), "GOFLAGS=-trimpath"), nil, batch)
	failed := regexp.MustCompile(`(?m)^--- FAIL: Test`)
	for i, m := range mutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			if broken[i] != "" {
				t.Fatal(broken[i])
			}
			out, err := b.Test(index[i])
			if err == nil {
				t.Fatalf("the tests passed with the mutant:\n%s", out)
			}
			if !failed.Match(out) {
				t.Fatalf("the tests failed for another reason than a failing test:\n%s", out)
			}
		})
	}
}
