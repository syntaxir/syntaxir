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

// TestOperatorDispatchMutantsFail is the negative control of the tests of the dispatch tables of the
// Operators Rule (design record 087, Mechanism C). Each mutant of the table makes the longest match
// pass over an operator that it must run, or record other expectations than the line that it passes
// over: the table is the one that every backend reads, so the tests that compare the build with the
// tables with the build without them must fail on it on the engines, in the generated Go parsers and
// in the TypeScript parsers. Each mutant of the engine's read of a row must fail the engines' test.
// The reads of the Go and TypeScript libraries have their mutants in the conformance cases of the
// Exec IR (conform.OprBrokenOps), which bind the libraries.
//
// The order of the expectations of a line is no mutant: a parse reports the expected items sorted, and
// a first terminal is a literal or a class, which carries no @error message whose order the record
// keeps. A row that holds more operators than it must is none either: the operators run and fail as
// they do without the table.
func TestOperatorDispatchMutantsFail(t *testing.T) {
	const (
		table  = "internal/ir/core/optable.go"
		engine = "internal/runtime/state/operators_rule.go"
		all    = "^(TestOperatorDispatchEngines|TestOperatorDispatchUnits|TestOperatorDispatchTSUnits)$"
	)
	everywhere := []string{"syntaxir.dev/sxir/internal/testing/opttest", "syntaxir.dev/sxir/internal/backend/codegen/golang/print", "syntaxir.dev/sxir/internal/backend/codegen/typescript/print"}
	engines := []string{"syntaxir.dev/sxir/internal/testing/opttest"}
	type edit struct{ old, new string }
	mutants := []struct {
		name, file string
		pkgs       []string
		edits      []edit
	}{
		{"a line without first terminals is passed over", table, everywhere, []edit{{"if !ok || slices.ContainsFunc(firsts, func(f *First) bool { return f.begins(c) }) {", "if slices.ContainsFunc(firsts, func(f *First) bool { return f.begins(c) }) {"}}},
		{"the table decides at a character that is not ASCII", table, everywhere, []edit{{"\tcase c == OpRowOther:\n\t\treturn true\n", "\tcase c == OpRowOther:\n\t\treturn false\n"}}},
		{"a negated class begins with its ranges", table, everywhere, []edit{{"\treturn in != f.Class.Negated\n", "\treturn in\n"}}},
		{"a case-insensitive literal begins in one case", table, everywhere, []edit{{"return f.Rune == rune(c) || f.Fold && f.Rune-'a'+'A' == rune(c)", "return f.Rune == rune(c)"}}},
		{"a choice begins with its first alternative", table, everywhere, []edit{{"\t\t\tfirsts = append(firsts, fs...)\n", "\t\t\tif len(firsts) == 0 {\n\t\t\t\tfirsts = append(firsts, fs...)\n\t\t\t}\n"}}},
		{"a sequence begins with its last item", table, everywhere, []edit{{"\t\treturn LineFirsts(n.Items[0])\n", "\t\treturn LineFirsts(n.Items[len(n.Items)-1])\n"}}},
		{"the first expectation alone", table, everywhere, []edit{{"\t\t\t\tt.Skip[i] = append(t.Skip[i], f.Exp)\n", "\t\t\t\tif len(t.Skip[i]) == 0 {\n\t\t\t\t\tt.Skip[i] = append(t.Skip[i], f.Exp)\n\t\t\t\t}\n"}}},
		{"a table for 65 operators", table, everywhere, []edit{{"const OpTableMax = 64", "const OpTableMax = 65"}}},
		{"the row leaves out the first operator", engine, engines, []edit{{"\treturn t.Rows[c]\n", "\treturn t.Rows[c] &^ 1\n"}}},
		{"the row of a byte past ASCII is that of its low bits", engine, engines, []edit{
			{"c = min(int(b), OperatorsRuleRowOther)", "c = int(b) & 127"},
			{"\t\tc = OperatorsRuleRowOther\n\t\tif 0 <= r && r < OperatorsRuleRowOther {\n\t\t\tc = int(r)\n\t\t}\n", "\t\tc = int(r) & 127\n"}}},
		{"the end of the input reads the row of NUL", engine, engines, []edit{{"\tc := OperatorsRuleRowEnd\n", "\tc := 0\n"}}},
		{"the read of the row examines nothing", engine, engines, []edit{{"\tp.touch(p.Pos + 1)\n\treturn t.Rows[c]\n", "\treturn t.Rows[c]\n"}}},
	}
	mutanttest.SkipUnlessChanged(t, table, engine, "internal/ir/code/exec/compose/operators.go", "internal/testing/codegentest/operator_dispatch.go")
	type entry struct {
		name, broken string
		pkgs         []string
		index        int
	}
	var entries []entry
	var batch []mutanttest.Mutant
	for _, m := range mutants {
		file, src := mutanttest.Source(t, m.file)
		e := entry{name: m.name, pkgs: m.pkgs, index: len(batch)}
		text := string(src)
		for _, ed := range m.edits {
			if n := strings.Count(text, ed.old); n != 1 {
				e.broken = fmt.Sprintf("%s has %d copies of %q, not one", m.file, n, ed.old)
				break
			}
			text = strings.Replace(text, ed.old, ed.new, 1)
		}
		if e.broken == "" {
			batch = append(batch, mutanttest.Mutant{Replace: map[string]string{file: text}, Pkgs: m.pkgs, Run: all})
		}
		entries = append(entries, e)
	}
	// -vet=off (in the Batch): the verdict reads what the tests report. The tests run in this module.
	b := mutanttest.NewBatch(t, "", append(os.Environ(), "GOFLAGS=-trimpath"), nil, batch)
	failed := regexp.MustCompile(`(?m)^--- FAIL: Test`)
	for _, e := range entries {
		t.Run(e.name, func(t *testing.T) {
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
