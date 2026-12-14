//go:build sxir_long

package opttest

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestGuardDemandMutantsFail is the negative control of the tests of the demands of guards
// (spec/flow-ir/lowering.md#guards): each mutant makes one guard form demand its input before the
// units of the calls that its skip counts, in the Flow tables that the generated parsers print, in
// their realization of the guard through trivia (execlower.TriviaSkips), in the closure engine or in
// the virtual machines,
// and the tests that compare the parses with guards with the evaluation must fail on it. The engines'
// test compares them with the engines without guards; the generated parsers' tests compare them with
// the engine. The mutants of the libraries of the generated parsers are the long-tier parts of those
// tests.
func TestGuardDemandMutantsFail(t *testing.T) {
	const (
		engines = "^TestGuardDemandsMatchEvaluation$"
		printed = "^(TestGeneratedStreamGuardDemands|TestStreamOracleGuardDemands)$"
	)
	generated := []string{"syntaxir.dev/sxir/internal/backend/codegen/golang/print", "syntaxir.dev/sxir/internal/backend/codegen/typescript/print"}
	targets := []triviaTarget{
		{"flow tables", "internal/middleend/flowlower/lower.go", generated, printed, []triviaMutant{
			{"a literal guard with calls demands its character", []triviaEdit{
				{"fails = call(flow.OpGuardLitHeldFails, g)", "fails = call(flow.OpGuardLitFails, g)"},
				{"\t\t\tif a.Guard.Lit && !events {\n", "\t\t\tif a.Guard.Lit {\n"}}},
			{"a class guard with calls demands its character", []triviaEdit{
				{"if !a.Guard.Lit && events && hch == \"\" {", "if false {"},
				{"} else if !a.Guard.Lit && !events && ch == \"\" {", "} else if !a.Guard.Lit && ch == \"\" {"},
				{"\t\t\tcase events:\n", "\t\t\tcase false:\n"}}},
		}},
		{"generated parsers", "internal/middleend/execlower/trivia.go", generated, printed, []triviaMutant{
			{"a guard through trivia demands its run", []triviaEdit{{"if after == nil && held != \"\" {", "if false {"}}},
			{"a guard through trivia demands its terms", []triviaEdit{
				{"\t\tcase t.Lit && held != \"\":\n", "\t\tcase false:\n"},
				{"\t\t\t\tif held != \"\" {\n\t\t\t\t\ttheld", "\t\t\t\tif false {\n\t\t\t\t\ttheld"}}},
		}},
		{"closure", "internal/backend/closure/builder.go", []string{"syntaxir.dev/sxir/internal/runtime/engine"}, engines, []triviaMutant{
			{"a guard with calls demands its character", []triviaEdit{{"if len(g.calls) == 0 || !p.DemandsMatter() {", "if true {"}}},
			{"a guard through trivia demands its run", []triviaEdit{{"ch, size, ok, held := p.DecodeHeld(p.Pos)", "ch, size, ok := p.Peek()\n\t\theld := true"}}},
			{"a guard through trivia demands its terms", []triviaEdit{{"if hit, held := t.terms[i].admitsHeld(p); hit || !held {",
				"if hit, held := t.terms[i].admits(p, new(state.ChoiceRead)), true; hit || !held {"}}},
			{"a guard through trivia walks its run before the calls", []triviaEdit{
				{"\t\tp.Pos = start\n\t\tp.SpendN(uint64(t.calls))\n\t\tif hot {", "\t\tp.Pos = start\n\t\tif hot {"},
				{"\t\tfor i := 0; demands && i < len(t.terms); i++ {", "\t\tp.SpendN(uint64(t.calls))\n\t\tfor i := 0; demands && i < len(t.terms); i++ {"}}},
		}},
		{"virtual machines", "internal/runtime/vm/flow.go", []string{"syntaxir.dev/sxir/internal/runtime/engine"}, engines, []triviaMutant{
			{"a guard through trivia demands its run", []triviaEdit{{"ch, size, ok, held := p.DecodeHeld(p.Pos)", "ch, size, ok := p.Peek()\n\t\theld := true"}}},
			{"a guard through trivia demands its terms", []triviaEdit{
				{"hit, held = p.MatchCharHeld(t.Rune, t.Fold)", "_, hit = p.MatchChar(t.Rune, t.Fold)\n\t\t\theld = true"},
				{"ch, _, more, held = p.DecodeHeld(p.Pos)", "ch, _, more = p.Peek()\n\t\t\t\theld = true"}}},
			{"a guard through trivia walks its run before the calls", []triviaEdit{
				{"\t\tp.Pos = start\n\t\tp.SpendN(uint64(x.Calls))\n\t\tif hot {", "\t\tp.Pos = start\n\t\tif hot {"},
				{"\t\tfor i := 0; demands && i < len(x.Terms); i++ {", "\t\tp.SpendN(uint64(x.Calls))\n\t\tfor i := 0; demands && i < len(x.Terms); i++ {"}}},
		}},
	}
	var files []string
	for _, tg := range targets {
		files = append(files, tg.file)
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
		file, src := mutanttest.Source(t, tg.file)
		for _, m := range tg.mutants {
			e := entry{target: tg.name, name: m.name, pkgs: tg.pkgs, index: len(batch)}
			text := string(src)
			for _, ed := range m.edits {
				if n := strings.Count(text, ed.old); n != 1 {
					e.broken = fmt.Sprintf("%s has %d copies of %q, not one", tg.file, n, ed.old)
					break
				}
				text = strings.Replace(text, ed.old, ed.new, 1)
			}
			if e.broken == "" {
				batch = append(batch, mutanttest.Mutant{Replace: map[string]string{file: text}, Pkgs: tg.pkgs, Run: tg.run})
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
