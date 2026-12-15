//go:build sxir_long

package opttest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// A demandMutant makes one guard form demand its input too early, or the input demand less than it
// examines, through edits of one source file.
type demandMutant struct {
	name  string
	edits []mutanttest.Edit
}

// A demandTarget is a group of mutants and the tests (run, in pkgs) that must fail on each.
type demandTarget struct {
	name    string
	pkgs    []string
	run     string
	mutants []demandMutant
}

// TestGuardDemandMutantsFail is the negative control of the tests of the demands of guards
// (spec/flow-ir/lowering.md#guards): each mutant makes one guard form demand its input before the
// units of the calls that its skip counts, in the Flow tables that the generated parsers print, in
// their realization of the guard through trivia (execlower.TriviaSkips), in the closure engine or in
// the virtual machines,
// and the tests that compare the parses with guards with the evaluation must fail on it. The mutants of
// the engine's input make a literal compared on loaded input, or a character completed from loaded
// bytes, demand nothing, so that where a limit interrupts depends on the chunks of the reader, and the
// engines' tests must fail on them too. The engines'
// test compares them with the engines without guards; the generated parsers' tests compare them with
// the engine. The mutants of the libraries of the generated parsers are the long-tier parts of those
// tests.
func TestGuardDemandMutantsFail(t *testing.T) {
	const (
		engines = "^TestGuardDemandsMatchEvaluation$"
		printed = "^(TestGeneratedStreamGuardDemands|TestStreamOracleGuardDemands)$"
		chunks  = "^(TestDemandsIgnoreChunking|TestGuardDemandsMatchEvaluation)$"
	)
	generated := []string{"syntaxir.dev/sxir/internal/backend/codegen/golang/print", "syntaxir.dev/sxir/internal/backend/codegen/typescript/print"}
	targets := []demandTarget{
		{"flow tables", generated, printed, []demandMutant{
			{"a literal guard with calls demands its character", []mutanttest.Edit{
				{File: "internal/middleend/flowlower/lower.go", Old: "fails = call(flow.OpGuardLitHeldFails, g)", New: "fails = call(flow.OpGuardLitFails, g)"},
				{File: "internal/middleend/flowlower/lower.go", Old: "\t\t\tif a.Guard.Lit && !events {\n", New: "\t\t\tif a.Guard.Lit {\n"}}},
			{"a class guard with calls demands its character", []mutanttest.Edit{
				{File: "internal/middleend/flowlower/lower.go", Old: "if !a.Guard.Lit && events && hch == \"\" {", New: "if false {"},
				{File: "internal/middleend/flowlower/lower.go", Old: "} else if !a.Guard.Lit && !events && ch == \"\" {", New: "} else if !a.Guard.Lit && ch == \"\" {"},
				{File: "internal/middleend/flowlower/lower.go", Old: "\t\t\tcase events:\n", New: "\t\t\tcase false:\n"}}},
		}},
		{"generated parsers", generated, printed, []demandMutant{
			{"a guard through trivia demands its run", []mutanttest.Edit{{File: "internal/middleend/execlower/trivia.go", Old: "if after == nil && held != \"\" {", New: "if false {"}}},
			{"a guard through trivia skips the demand of the character that stops its run", []mutanttest.Edit{{File: "internal/middleend/execlower/trivia.go",
				Old: "\t\temit(primDo(flow.OpGuardDemand, prim.Guard{Class: g.Scan, Exp: scan.Exp}))\n", New: ""}}},
			{"a guard through trivia demands its terms", []mutanttest.Edit{
				{File: "internal/middleend/execlower/trivia.go", Old: "\t\tcase t.Lit && held != \"\":\n", New: "\t\tcase false:\n"},
				{File: "internal/middleend/execlower/trivia.go", Old: "\t\t\t\tif held != \"\" {\n\t\t\t\t\ttheld", New: "\t\t\t\tif false {\n\t\t\t\t\ttheld"}}},
		}},
		{"closure", []string{"syntaxir.dev/sxir/internal/runtime/engine"}, engines, []demandMutant{
			{"a guard with calls demands its character", []mutanttest.Edit{{File: "internal/backend/closure/builder.go", Old: "if len(g.calls) == 0 || !p.DemandsMatter() {", New: "if true {"}}},
			{"a guard through trivia demands its run", []mutanttest.Edit{{File: "internal/backend/closure/builder.go", Old: "\t\tif demands {\n\t\t\tvar held bool\n", New: "\t\tif false {\n\t\t\tvar held bool\n"}}},
			{"a guard through trivia demands its terms", []mutanttest.Edit{{File: "internal/backend/closure/builder.go", Old: "\t\tif demands {\n\t\t\thit, held = t.terms[i].admitsHeld(p)\n",
				New: "\t\tif false {\n\t\t\thit, held = t.terms[i].admitsHeld(p)\n"}}},
			{"a guard through trivia skips the demand of the character that stops its run", []mutanttest.Edit{{File: "internal/backend/closure/builder.go",
				Old: "\t\t\tp.Peek() // the character that stops the run, as the scan reads it\n", New: ""}}},
			{"a guard through trivia walks its run before the calls", []mutanttest.Edit{
				{File: "internal/backend/closure/builder.go", Old: "\t\tp.Pos = start\n\t\tp.SpendN(uint64(t.calls))\n\t\tif hot {", New: "\t\tp.Pos = start\n\t\tif hot {"},
				{File: "internal/backend/closure/builder.go", Old: "\t\tfor i := 0; demands && i < len(t.terms); i++ {", New: "\t\tp.SpendN(uint64(t.calls))\n\t\tfor i := 0; demands && i < len(t.terms); i++ {"}}},
		}},
		{"virtual machines", []string{"syntaxir.dev/sxir/internal/runtime/engine"}, engines, []demandMutant{
			{"a guard through trivia demands its run", []mutanttest.Edit{{File: "internal/runtime/vm/flow.go", Old: "ch, size, ok, held := vm.triviaRead(p, demands)", New: "ch, size, ok, held := vm.triviaRead(p, false)"}}},
			{"a guard through trivia demands its terms", []mutanttest.Edit{
				{File: "internal/runtime/vm/flow.go", Old: "case t.Lit && demands:\n", New: "case false:\n"},
				{File: "internal/runtime/vm/flow.go", Old: "ch, _, more, held = vm.triviaRead(p, demands)", New: "ch, _, more, held = vm.triviaRead(p, false)"}}},
			{"a guard through trivia skips the demand of the character that stops its run", []mutanttest.Edit{{File: "internal/runtime/vm/flow.go",
				Old: "\t\t\tp.Peek() // the character that stops the run, as the scan reads it\n", New: ""}}},
			{"a guard through trivia walks its run before the calls", []mutanttest.Edit{
				{File: "internal/runtime/vm/flow.go", Old: "\t\tp.Pos = start\n\t\tp.SpendN(uint64(x.Calls))\n\t\tif hot {", New: "\t\tp.Pos = start\n\t\tif hot {"},
				{File: "internal/runtime/vm/flow.go", Old: "\t\tfor i := 0; demands && i < len(x.Terms); i++ {", New: "\t\tp.SpendN(uint64(x.Calls))\n\t\tfor i := 0; demands && i < len(x.Terms); i++ {"}}},
		}},
		{"loaded input", []string{"syntaxir.dev/sxir/internal/runtime/engine"}, chunks, []demandMutant{
			{"completing a character from loaded bytes demands nothing", []mutanttest.Edit{{File: "internal/runtime/state/input.go",
				Old: "\t\t\tif !in.Fill(i + k + 1) {\n", New: "\t\t\tif !in.fill(i + k + 1) {\n"}}},
			{"a literal compared on input loaded to its end demands nothing", []mutanttest.Edit{{File: "internal/runtime/state/input.go",
				Old: "\t\t\tp.demandLoaded(end)\n", New: "\t\t\t_ = end\n"}}},
		}},
	}
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, tg := range targets {
		for _, m := range tg.mutants {
			for _, ed := range m.edits {
				if !slices.Contains(files, ed.File) {
					files = append(files, ed.File)
				}
			}
		}
	}
	mutanttest.SkipUnlessChanged(t, files...)
	type entry struct {
		target, name, broken string
		pkgs                 []string
		index                int
	}
	var entries []entry
	var batch []mutanttest.Mutant
	for _, tg := range targets {
		for _, m := range tg.mutants {
			e := entry{target: tg.name, name: m.name, pkgs: tg.pkgs, index: len(batch)}
			replace := map[string]string{}
			for _, ed := range m.edits {
				path := filepath.Join(root, filepath.FromSlash(ed.File))
				text, ok := replace[path]
				if !ok {
					src, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					text = string(src)
				}
				if text, err = ed.Apply(text); err != nil {
					e.broken = err.Error()
					break
				}
				replace[path] = text
			}
			if e.broken == "" {
				batch = append(batch, mutanttest.Mutant{Replace: replace, Pkgs: tg.pkgs, Run: tg.run})
			}
			entries = append(entries, e)
		}
	}
	b := mutanttest.NewBatch(t, "", mutantEnv(t), nil, batch)
	failed := regexp.MustCompile(`(?m)^--- FAIL: Test`)
	for _, e := range entries {
		t.Run(e.target+"/"+e.name, func(t *testing.T) {
			t.Parallel()
			if e.broken != "" {
				t.Fatal(e.broken)
			}
			out, err := b.Test(e.index)
			if err == nil {
				t.Fatalf("the tests passed with the mutant:\n%s", out)
			}
			if !failed.Match(out) {
				t.Fatalf("the tests failed for another reason than a failing test:\n%s", out)
			}
			for _, p := range e.pkgs {
				if !strings.Contains(string(out), "FAIL\t"+p) {
					t.Errorf("the tests of %s passed with the mutant:\n%s", p, out)
				}
			}
		})
	}
}
