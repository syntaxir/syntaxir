//go:build sxir_long

package opttest

import (
	"fmt"
	"os"
	"regexp"
	"strings"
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
		name, file, old, new string
		pkgs                 []string
		run                  string
	}
	mutants := []mutant{
		{"skip over a memoized call", "internal/runtime/state/call_ops.go",
			"if r.Leader || p.memoized(r) {", "if r.Leader {", []string{"."}, engines},
		{"Go guard without the lowering's keep without limit controls", "internal/middleend/flowplan/dispatch.go",
			"if a.Guard == nil || o.Guards == lowerdata.GuardsNone {", "if a.Guard == nil || o.Guards == lowerdata.GuardsNone || !o.Logical {",
			[]string{goPrint}, goTests},
	}
	var files []string
	for _, m := range mutants {
		files = append(files, m.file)
	}
	mutanttest.SkipUnlessChanged(t, files...)
	broken := make([]string, len(mutants))
	index := make([]int, len(mutants))
	var batch []mutanttest.Mutant
	for i, m := range mutants {
		file, src := mutanttest.Source(t, m.file)
		if n := strings.Count(string(src), m.old); n != 1 {
			broken[i] = fmt.Sprintf("%s has %d copies of %q, not one", m.file, n, m.old)
			continue
		}
		index[i] = len(batch)
		batch = append(batch, mutanttest.Mutant{Replace: map[string]string{file: strings.Replace(string(src), m.old, m.new, 1)}, Pkgs: m.pkgs, Run: m.run})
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
