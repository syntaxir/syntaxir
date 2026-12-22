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

// TestGuardDepthMutantsFail is the negative control of the nesting tests of the guards of first
// characters (codegentest.NestingCases): a guard whose alternative calls rules on a cycle before its
// first terminal skips only where the nesting limit allows those calls, and is otherwise refused, so
// that the evaluation's call ends the parse at the limit
// (spec/runtime/parsing.md#evaluations-of-rules). Each mutant drops that refusal in one place: the
// depth of the guard (core.First.Depth), which every backend reads, the closure's test of it, and the
// test that the generated Go and TypeScript parsers print for the guard of a literal and of a class.
// The tests that compare each backend with the engine's build without guards must fail on it. The
// virtual machines keep no guard with calls on the way (lowerdata.GuardsEvent), so their guards have
// the depth 0 and no mutant of theirs is observable.
func TestGuardDepthMutantsFail(t *testing.T) {
	const (
		engines = "^TestSkipStoresAtTheNestingLimit$"
		goTests = "^TestSkipStoresAtTheNestingLimitGenerated$"
		tsTests = "^TestSkipStoresAtTheNestingLimitTS$"
		goPrint = "syntaxir.dev/sxir/internal/backend/codegen/golang/print"
		tsPrint = "syntaxir.dev/sxir/internal/backend/codegen/typescript/print"
	)
	type mutant struct {
		name, file, old, new string
		pkgs                 []string
		run                  string
	}
	mutants := []mutant{
		{"no depth of a recursive call", "internal/ir/core/attrs.go", "\tg.Depth++\n", "", []string{".", goPrint, tsPrint},
			"^(TestSkipStoresAtTheNestingLimit|TestSkipStoresAtTheNestingLimitGenerated|TestSkipStoresAtTheNestingLimitTS)$"},
		{"closure without the nesting limit", "internal/backend/closure/builder.go",
			"!g.admits(p, &read) && p.Depth+g.depth <= p.MaxDepth && p.SkipGuarded(g.calls, g.exact)", "!g.admits(p, &read) && p.SkipGuarded(g.calls, g.exact)",
			[]string{"."}, engines},
		{"Go class guard without the nesting limit", "internal/backend/codegen/golang/print/prim_ops.go",
			"chIdent.ReplaceAllString(cond, args[0]), depthLimit(guard.Depth))", "chIdent.ReplaceAllString(cond, args[0]), depthLimit(0))", []string{goPrint}, goTests},
		{"Go literal guard without the nesting limit", "internal/backend/codegen/golang/print/prim_ops.go",
			"guard.Rune, guard.Fold, depthLimit(guard.Depth))", "guard.Rune, guard.Fold, depthLimit(0))", []string{goPrint}, goTests},
		{"TypeScript class guard without the nesting limit", "internal/backend/codegen/typescript/print/prim_ops.go",
			"tsClassIn(p.class(guard.Class), ch), tsDepthLimit(guard.Depth))", "tsClassIn(p.class(guard.Class), ch), tsDepthLimit(0))", []string{tsPrint}, tsTests},
		{"TypeScript literal guard without the nesting limit", "internal/backend/codegen/typescript/print/prim_ops.go",
			"guard.Rune, guard.Fold, tsDepthLimit(guard.Depth))", "guard.Rune, guard.Fold, tsDepthLimit(0))", []string{tsPrint}, tsTests},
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
	// -vet=off (in the Batch): the verdict reads what the tests report. The tests run in this module.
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
			for _, p := range m.pkgs {
				if p != "." && !strings.Contains(string(out), "FAIL\t"+p) {
					t.Errorf("the tests of %s passed with the mutant:\n%s", p, out)
				}
			}
		})
	}
}
