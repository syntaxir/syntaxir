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

// A triviaMutant breaks the skip of an alternative through leading trivia in one implementation: each
// edit replaces the only copy of old in file (slash-separated, from the module root).
type triviaMutant struct {
	name  string
	edits []triviaEdit
}

type triviaEdit struct{ old, new string }

// A triviaTarget is an implementation of the skip and the tests that bind it, every package of which
// must fail with each of its mutants.
type triviaTarget struct {
	name, file string
	pkgs       []string
	run        string
	mutants    []triviaMutant
}

// TestTriviaGuardMutantsFail is the negative control of the tests of the guards through trivia: each
// mutant breaks one part of the skip (spec/runtime/parsing.md#evaluations-of-rules) in the closure, in
// the virtual machines, or in the realization that the generated Go and TypeScript parsers print
// (execlower.TriviaSkips), the walk of a long run through its scan site and the check before each
// read of the run included (in the engines' check and the libraries' as well), or the check before the
// read of a first-character guard with calls on the way (in the closure, the Flow lowering and the
// lowering options of the generators' stream tables), and the tests that
// compare the build with the guards with the build without them must fail on it. The engines' tests
// run the corpus of design record 083 with traced parses and Documents, the nesting limit and the
// default limit of a stream; the generated parsers' tests compare them with the engine, at the
// nesting limit and at the default limit of a stream.
//
// The order in which the skip records the terms' expectations is no mutant: a parse reports the
// expected items sorted, and a term of a guard is a literal or a class, which carries no @error message
// whose order the record keeps.
func TestTriviaGuardMutantsFail(t *testing.T) {
	const (
		engines = "^(TestEqualUnitsSettingsKeepTheEngines|TestTriviaGuardsAtTheNestingLimit|TestTriviaGuardsInLoadedModules|TestTriviaGuardsAtTheStreamLimit)$"
		printed = "^(TestEqualUnitsCorpus|TestEqualUnitsTSCorpus|TestTriviaGuardsAtTheNestingLimitGenerated|TestTriviaGuardsAtTheNestingLimitTS|TestTriviaGuardsAtTheStreamLimitGenerated|TestTriviaGuardsAtTheStreamLimitTS)$"
	)
	targets := []triviaTarget{
		{"closure", "internal/backend/closure/builder.go", []string{"."}, engines, []triviaMutant{
			{"no nesting limit", []triviaEdit{{"p.Depth+t.depth <= p.MaxDepth && t.skips(p)", "t.skips(p)"}}},
			{"expectations at the position", []triviaEdit{{"\tp.Expect(p.Pos, t.desc)\n\tfor i := range t.terms {\n\t\tp.Expect(p.Pos, t.terms[i].desc)\n",
				"\tp.Expect(start, t.desc)\n\tfor i := range t.terms {\n\t\tp.Expect(start, t.terms[i].desc)\n"}}},
			{"units of the calls only", []triviaEdit{{"p.SpendN(uint64(t.calls + run))", "p.SpendN(uint64(t.calls + 0*run))"}}},
			{"one unit too many", []triviaEdit{{"p.SpendN(uint64(t.calls + run))", "p.SpendN(uint64(t.calls + run + 1))"}}},
			{"literal terms compared exactly", []triviaEdit{{"\t\tt.terms = append(t.terms, b.guard(&g.Terms[i]))\n",
				"\t\tf := g.Terms[i]\n\t\tf.Fold = false\n\t\tt.terms = append(t.terms, b.guard(&f))\n"}}},
			{"the first term alone", []triviaEdit{{"if t.terms[i].admits(p, &read) {", "if t.terms[i].admits(p, &read) && i == 0 {"}}},
			{"the scan site ignored", []triviaEdit{{"if t.walk != nil && count >= p.Tuning().ScanHotSpan() {", "if false && t.walk != nil && count >= p.Tuning().ScanHotSpan() {"}}},
			{"no check before a read", []triviaEdit{{"\t\tp.SkipCheck(uint64(t.calls), uint64(p.Pos-start))\n", ""}}},
		}},
		{"virtual machines", "internal/runtime/vm/flow.go", []string{"."}, engines, []triviaMutant{
			{"no nesting limit", []triviaEdit{{"if !vm.inlined || p.Inserting() || p.Depth+x.Depth > p.MaxDepth {", "if !vm.inlined || p.Inserting() {"}}},
			{"expectations at the position", []triviaEdit{{"\texpect(p, x.Scan.Expect)\n\tfor i := range x.Terms {\n\t\texpect(p, x.Terms[i].Expect)\n\t}\n\trun := p.Pos - start\n\tp.Pos = start\n",
				"\trun := p.Pos - start\n\tp.Pos = start\n\texpect(p, x.Scan.Expect)\n\tfor i := range x.Terms {\n\t\texpect(p, x.Terms[i].Expect)\n\t}\n"}}},
			{"units of the calls only", []triviaEdit{{"p.SpendN(uint64(x.Calls + run))", "p.SpendN(uint64(x.Calls + 0*run))"}}},
			{"one unit too many", []triviaEdit{{"p.SpendN(uint64(x.Calls + run))", "p.SpendN(uint64(x.Calls + run + 1))"}}},
			{"literal terms compared exactly", []triviaEdit{{"_, hit = p.MatchChar(t.Rune, t.Fold)", "_, hit = p.MatchChar(t.Rune, false)"}}},
			{"the first term alone", []triviaEdit{{"\t\tif hit {\n\t\t\tp.Pos = start\n\t\t\treturn false\n", "\t\tif hit && i == 0 {\n\t\t\tp.Pos = start\n\t\t\treturn false\n"}}},
			{"the scan site ignored", []triviaEdit{{"x.Site != 0 && count >= span {", "false && x.Site != 0 && count >= span {"}}},
			{"no check before a read", []triviaEdit{{"\t\tp.SkipCheck(uint64(x.Calls), uint64(p.Pos-start))\n", ""}}},
		}},
		{"first-character guards of the closure", "internal/backend/closure/builder.go", []string{"."}, "^TestTriviaGuardsAtTheStreamLimit$", []triviaMutant{
			{"no check before a read", []triviaEdit{{"if g.check {", "if false {"}}},
		}},
		{"engine check", "internal/runtime/state/budget_input.go", []string{"."}, engines, []triviaMutant{
			{"no check", []triviaEdit{{"if BudgetControlsEnabled && p.Control != nil && p.Control.Adaptive {\n\t\tp.Control.skipCheck(calls, run)", "if false {\n\t\tp.Control.skipCheck(calls, run)"}}},
		}},
		{"generated parsers", "internal/middleend/execlower/trivia.go",
			[]string{"syntaxir.dev/sxir/internal/backend/codegen/golang/print", "syntaxir.dev/sxir/internal/backend/codegen/typescript/print"}, printed, []triviaMutant{
				{"no nesting limit", []triviaEdit{{"\t\tt := g.Terms[i]\n\t\tvar fails code.Expr\n", "\t\tt := g.Terms[i]\n\t\tt.Depth = 0\n\t\tvar fails code.Expr\n"}}},
				{"expectations at the position", []triviaEdit{
					{"emit(primDo(flow.OpExpect, prim.Expectation{Exp: scan.Exp}, code.R(prim.Pos)))", "emit(primDo(flow.OpExpect, prim.Expectation{Exp: scan.Exp}, code.L(start)))"},
					{"prim.Expectation{Exp: g.Terms[i].Exp}, code.R(prim.Pos)))", "prim.Expectation{Exp: g.Terms[i].Exp}, code.L(start)))"}}},
				{"units of the calls only", []triviaEdit{{"emit(primDo(flow.OpSkipUnits, nil, code.Int(int64(g.Calls)), code.L(start)))", "emit(primDo(flow.OpSkipUnits, nil, code.Int(int64(g.Calls)), code.R(prim.Pos)))"}}},
				{"one unit too many", []triviaEdit{{"emit(primDo(flow.OpSkipUnits, nil, code.Int(int64(g.Calls)), code.L(start)))", "emit(primDo(flow.OpSkipUnits, nil, code.Int(int64(g.Calls)+1), code.L(start)))"}}},
				{"literal terms compared exactly", []triviaEdit{{"\t\tt := g.Terms[i]\n\t\tvar fails code.Expr\n", "\t\tt := g.Terms[i]\n\t\tt.Fold = false\n\t\tvar fails code.Expr\n"}}},
				{"the first term alone", []triviaEdit{{"\t\temit(&code.If{Cond: code.Not(fails), Then: back()})\n", "\t\tif i == 0 {\n\t\t\temit(&code.If{Cond: code.Not(fails), Then: back()})\n\t\t}\n"}}},
				{"the scan site ignored", []triviaEdit{{"\tif count != \"\" {\n\t\t// A run of a scan site", "\tif false && count != \"\" {\n\t\t// A run of a scan site"}}},
				{"no check before a read", []triviaEdit{{"if after == nil && r.logical && r.streams {", "if false && after == nil && r.logical && r.streams {"}}},
			}},
		{"first-character guards of generated parsers", "internal/middleend/flowlower/lower.go",
			[]string{"syntaxir.dev/sxir/internal/backend/codegen/golang/print", "syntaxir.dev/sxir/internal/backend/codegen/typescript/print"},
			"^(TestTriviaGuardsAtTheStreamLimitGenerated|TestTriviaGuardsAtTheStreamLimitTS)$", []triviaMutant{
				{"no check before a read", []triviaEdit{{"if l.opts.Logical && l.opts.Streams && len(skipped) > 0 {", "if false {"}}},
			}},
		{"Go streams", "internal/backend/codegen/golang/golang.go", []string{"syntaxir.dev/sxir/internal/backend/codegen/golang/print"},
			"^TestTriviaGuardsAtTheStreamLimitGenerated$", []triviaMutant{
				{"tables lowered without streams", []triviaEdit{{"\tstreams := o.Stream\n", "\tstreams := false\n"}}},
			}},
		{"TypeScript streams", "internal/backend/codegen/typescript/typescript.go", []string{"syntaxir.dev/sxir/internal/backend/codegen/typescript/print"},
			"^TestTriviaGuardsAtTheStreamLimitTS$", []triviaMutant{
				{"stream table lowered without streams", []triviaEdit{{"cfg.Suspend, cfg.Streams = true, true", "cfg.Suspend, cfg.Streams = true, false"}}},
			}},
		{"Go library", "pkg/runtime/libgo/units.go", []string{"syntaxir.dev/sxir/internal/backend/codegen/golang/print"},
			"^TestTriviaGuardsAtTheStreamLimitGenerated$", []triviaMutant{
				{"no check", []triviaEdit{{"\tif p.units.adaptive {\n\t\tp.skipRunCheck(n, from)\n", "\tif false {\n\t\tp.skipRunCheck(n, from)\n"}}},
			}},
		{"TypeScript library", "internal/backend/codegen/typescript/lib/lib.ts", []string{"syntaxir.dev/sxir/internal/backend/codegen/typescript/print"},
			"^TestTriviaGuardsAtTheStreamLimitTS$", []triviaMutant{
				{"no check", []triviaEdit{{"if (this.adaptive && c !== null && c.exceeds(this.units + n)) {", "if (false && this.adaptive && c !== null && c.exceeds(this.units + n)) {"}}},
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
	// -vet=off (in the Batch): the verdict reads what the tests report. The tests run in this module.
	b := mutanttest.NewBatch(t, "", append(os.Environ(), "GOFLAGS=-trimpath"), nil, batch)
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
			// Each package of the generated parsers must fail with it.
			for _, p := range e.pkgs {
				if p != "." && !strings.Contains(string(out), "FAIL\t"+p) {
					t.Errorf("the tests of %s passed with the mutant:\n%s", p, out)
				}
			}
		})
	}
}
