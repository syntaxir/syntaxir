//go:build sxir_long

package opttest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestGuardDepthMutantsFail is the negative control of the nesting tests of the guards of first
// characters (codegentest.NestingCases): a guard whose alternative calls rules on a cycle before its
// first terminal skips only where the nesting limit allows those calls, and is otherwise refused, so
// that the evaluation's call ends the parse at the limit
// (spec/runtime/parsing.md#evaluations-of-rules). Each mutant drops that refusal in one place: the
// depth of the guard (core.First.Depth), which every backend reads, the closure's test of it, and the
// test that the generated Go and TypeScript parsers print for the guard of a literal and of a class. A
// generated Go parser tests an ASCII literal in place and any other through the library, each with a
// test of the depth of its own, so each has a mutant.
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
		name string
		edit mutanttest.Edit
		pkgs []string
		run  string
	}
	mutants := []mutant{
		{"no depth of a recursive call", mutanttest.Edit{File: "internal/ir/core/attrs.go", Old: "\tg.Depth++\n"}, []string{".", goPrint, tsPrint},
			"^(TestSkipStoresAtTheNestingLimit|TestSkipStoresAtTheNestingLimitGenerated|TestSkipStoresAtTheNestingLimitTS)$"},
		{"closure without the nesting limit", mutanttest.Edit{File: "internal/backend/closure/builder.go",
			Old: "!g.admits(p, &read) && p.Depth+g.depth <= p.MaxDepth && p.SkipGuarded(g.calls, g.exact)", New: "!g.admits(p, &read) && p.SkipGuarded(g.calls, g.exact)"},
			[]string{"."}, engines},
		{"Go class guard without the nesting limit", mutanttest.Edit{File: "internal/backend/codegen/golang/print/prim_ops.go",
			Old: "chIdent.ReplaceAllString(cond, args[0]), depthLimit(guard.Depth))", New: "chIdent.ReplaceAllString(cond, args[0]), depthLimit(0))"}, []string{goPrint}, goTests},
		{"Go literal guard in place without the nesting limit", mutanttest.Edit{File: "internal/backend/codegen/golang/print/prim_ops.go",
			Old: "p.guardLitFailsInPlace(guard.Rune), depthLimit(guard.Depth))", New: "p.guardLitFailsInPlace(guard.Rune), depthLimit(0))"}, []string{goPrint}, goTests},
		{"Go literal guard by the library without the nesting limit", mutanttest.Edit{File: "internal/backend/codegen/golang/print/prim_ops.go",
			Old: "guard.Rune, guard.Fold, depthLimit(guard.Depth))", New: "guard.Rune, guard.Fold, depthLimit(0))"}, []string{goPrint}, goTests},
		{"TypeScript class guard without the nesting limit", mutanttest.Edit{File: "internal/backend/codegen/typescript/print/prim_ops.go",
			Old: "tsClassIn(p.class(guard.Class), ch), tsDepthLimit(guard.Depth))", New: "tsClassIn(p.class(guard.Class), ch), tsDepthLimit(0))"}, []string{tsPrint}, tsTests},
		{"TypeScript literal guard without the nesting limit", mutanttest.Edit{File: "internal/backend/codegen/typescript/print/prim_ops.go",
			Old: "guard.Rune, guard.Fold, tsDepthLimit(guard.Depth))", New: "guard.Rune, guard.Fold, tsDepthLimit(0))"}, []string{tsPrint}, tsTests},
	}
	var files []string
	for _, m := range mutants {
		files = append(files, m.edit.File)
	}
	mutanttest.SkipUnlessChanged(t, files...)
	broken := make([]string, len(mutants))
	index := make([]int, len(mutants))
	var batch []mutanttest.Mutant
	root := codegentest.ModuleRoot()
	for i, m := range mutants {
		file := filepath.Join(root, filepath.FromSlash(m.edit.File))
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		out, err := m.edit.Apply(string(src))
		if err != nil {
			broken[i] = err.Error()
			continue
		}
		index[i] = len(batch)
		batch = append(batch, mutanttest.Mutant{Replace: map[string]string{file: out}, Pkgs: m.pkgs, Run: m.run})
	}
	// -vet=off (in the Batch): the verdict reads what the tests report. The tests run in this module.
	b := mutanttest.NewBatch(t, "", append(os.Environ(), childexec.ModuleGoFlags()), nil, batch)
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
