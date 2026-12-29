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

// TestOperatorDispatchMutantsFail is the negative control of the tests of the dispatch tables of the
// Operators Rule (design record 087, Mechanism C). Each mutant of the table makes the longest match
// pass over an operator that it must run, or record other expectations than the line that it passes
// over: the table is the one that every backend reads, so the tests that compare the build with the
// tables with the build without them must fail on it on the engines, in the generated Go parsers and
// in the TypeScript parsers. Each mutant of the engine's read of a row must fail the engines' test.
// The reads of the Go and TypeScript libraries have their mutants in the conformance cases of the
// Exec IR (conform.OprBrokenOps), which bind the libraries.
//
// The mutants that read the row at the start of the longest match, as no result of a parse whose input
// is there shows, must fail the tests of where a parse demands its input: in the compositions, from
// which the functions printed per rule and the TypeScript parsers are printed when they are
// generated, and in the two printed forms of the engine.
//
// A row that leaves out a line without first terminals must fail the test of the table itself: every
// reader runs an operator without expectations to record and does not look for it in the row, so no
// parse shows the mutant.
//
// The order of the expectations of a line is no mutant: a parse reports the expected items sorted, and
// a first terminal is a literal or a class, which carries no @error message whose order the record
// keeps. A row that holds more operators than it must is none either: the operators run and fail as
// they do without the table. So is the row of NUL read at the end of the input, which holds every
// operator of the row of the end and those whose first terminals accept NUL.
func TestOperatorDispatchMutantsFail(t *testing.T) {
	const all = "^(TestNewOpTable|TestOperatorDispatchEngines|TestOperatorDispatchUnits|TestOperatorDispatchTSUnits)$"
	everywhere := []string{"syntaxir.dev/sxir/internal/testing/opttest", "syntaxir.dev/sxir/internal/backend/codegen/golang/print", "syntaxir.dev/sxir/internal/backend/codegen/typescript/print"}
	const demand = "^(TestOperatorDispatchDemand|TestOperatorDispatchDemandGo|TestOperatorDispatchDemandTS)$"
	generated := []string{"syntaxir.dev/sxir/internal/backend/codegen/golang/print", "syntaxir.dev/sxir/internal/backend/codegen/typescript/print"}
	engines := []string{"syntaxir.dev/sxir/internal/testing/opttest"}
	table := []string{"syntaxir.dev/sxir/internal/ir/core"}
	type mutant struct {
		name  string
		pkgs  []string
		edits []mutanttest.Edit
	}
	// The tests of demand run on the mutants of demand alone, and the others on the rest.
	demands := []mutant{
		{"the generated parsers read the row before the operators", generated, []mutanttest.Edit{
			{File: "internal/ir/code/exec/compose/operators.go", Old: "\t\t\tfirst := slices.IndexFunc(ops, func(op StaticOperator) bool { return op.Passed })\n", New: "\t\t\tfirst := slices.IndexFunc(ops, func(op StaticOperator) bool { return op.Passed })\n\t\t\tif first >= 0 {\n\t\t\t\tb.Set(\"row\", C(\"opr.row\", t))\n\t\t\t}\n"},
			{File: "internal/ir/code/exec/compose/operators.go", Old: "\t\t\t\tb.Var(\"read\", TBool)\n", New: "\t\t\t\tb.Var(\"read\", TBool)\n\t\t\t\tb.Set(\"row\", C(\"opr.row\", t))\n"}}},
		{"the closure engine and the recursive VM read the row before the operators", engines, []mutanttest.Edit{{File: "internal/runtime/state/operators_exec.go", Old: "\tif t != nil {\n", New: "\tif t != nil {\n\t\trow = p.OperatorsRuleRow(t)\n"}}},
		{"the iterative VM reads the row before the operators", engines, []mutanttest.Edit{{File: "internal/runtime/state/operators_exec.go", Old: "\tst.T = t\n", New: "\tst.T = t\n\tif t != nil {\n\t\tp.OperatorsRuleRow(t)\n\t}\n"}}},
	}
	mutants := []mutant{
		{"the rows leave out a line without first terminals", table, []mutanttest.Edit{{File: "internal/ir/core/optable.go", Old: "if !ok || slices.ContainsFunc(firsts, func(f *First) bool { return f.begins(c) }) {", New: "if slices.ContainsFunc(firsts, func(f *First) bool { return f.begins(c) }) {"}}},
		{"a choice with an alternative without first terminals is passed over", everywhere, []mutanttest.Edit{{File: "internal/ir/core/optable.go", Old: "\t\t\tif !ok {\n\t\t\t\treturn nil, false\n\t\t\t}\n", New: "\t\t\tif !ok {\n\t\t\t\tcontinue\n\t\t\t}\n"}}},
		{"the table decides at a character that is not ASCII", everywhere, []mutanttest.Edit{{File: "internal/ir/core/optable.go", Old: "\tcase c == OpRowOther:\n\t\treturn true\n", New: "\tcase c == OpRowOther:\n\t\treturn false\n"}}},
		{"a negated class begins with its ranges", everywhere, []mutanttest.Edit{{File: "internal/ir/core/optable.go", Old: "\treturn in != f.Class.Negated\n", New: "\treturn in\n"}}},
		{"a case-insensitive literal begins in one case", everywhere, []mutanttest.Edit{{File: "internal/ir/core/optable.go", Old: "return f.Rune == rune(c) || f.Fold && f.Rune-'a'+'A' == rune(c)", New: "return f.Rune == rune(c)"}}},
		{"a choice begins with its first alternative", everywhere, []mutanttest.Edit{{File: "internal/ir/core/optable.go", Old: "\t\t\tfirsts = append(firsts, fs...)\n", New: "\t\t\tif len(firsts) == 0 {\n\t\t\t\tfirsts = append(firsts, fs...)\n\t\t\t}\n"}}},
		{"a sequence begins with its last item", everywhere, []mutanttest.Edit{{File: "internal/ir/core/optable.go", Old: "\t\treturn LineFirsts(n.Items[0])\n", New: "\t\treturn LineFirsts(n.Items[len(n.Items)-1])\n"}}},
		{"the first expectation alone", everywhere, []mutanttest.Edit{{File: "internal/ir/core/optable.go", Old: "\t\t\t\tt.Skip[i] = append(t.Skip[i], f.Exp)\n", New: "\t\t\t\tif len(t.Skip[i]) == 0 {\n\t\t\t\t\tt.Skip[i] = append(t.Skip[i], f.Exp)\n\t\t\t\t}\n"}}},
		{"a table for 65 operators", everywhere, []mutanttest.Edit{{File: "internal/ir/core/optable.go", Old: "const OpTableMax = 64", New: "const OpTableMax = 65"}}},
		{"the row leaves out the first operator", engines, []mutanttest.Edit{{File: "internal/runtime/state/operators_rule.go", Old: "\treturn t.Rows[c]\n", New: "\treturn t.Rows[c] &^ 1\n"}}},
		{"the row of a byte past ASCII is that of its low bits", engines, []mutanttest.Edit{
			{File: "internal/runtime/state/operators_rule.go", Old: "c = min(int(b), OperatorsRuleRowOther)", New: "c = int(b) & 127"},
			{File: "internal/runtime/state/operators_rule.go", Old: "\t\tc = OperatorsRuleRowOther\n\t\tif 0 <= r && r < OperatorsRuleRowOther {\n\t\t\tc = int(r)\n\t\t}\n", New: "\t\tc = int(r) & 127\n"}}},
		{"the read of the row examines nothing", engines, []mutanttest.Edit{{File: "internal/runtime/state/operators_rule.go", Old: "\tp.touch(p.Pos + 1)\n\treturn t.Rows[c]\n", New: "\treturn t.Rows[c]\n"}}},
	}
	mutanttest.SkipUnlessChanged(t, "internal/ir/core", "internal/runtime/state", "internal/ir/code/exec/compose", "internal/testing/codegentest")
	root := codegentest.ModuleRoot()
	type entry struct {
		name, broken string
		pkgs         []string
		index        int
	}
	var entries []entry
	var batch []mutanttest.Mutant
	for i, m := range append(demands, mutants...) {
		run := all
		if i < len(demands) {
			run = demand
		}
		e := entry{name: m.name, pkgs: m.pkgs, index: len(batch)}
		replace := map[string]string{}
		for _, ed := range m.edits {
			abs := filepath.Join(root, filepath.FromSlash(ed.File))
			text, ok := replace[abs]
			if !ok {
				src, err := os.ReadFile(abs)
				if err != nil {
					t.Fatal(err)
				}
				text = string(src)
			}
			text, err := ed.Apply(text)
			if err != nil {
				e.broken = err.Error()
				break
			}
			replace[abs] = text
		}
		if e.broken == "" {
			batch = append(batch, mutanttest.Mutant{Replace: replace, Pkgs: m.pkgs, Run: run})
		}
		entries = append(entries, e)
	}
	// -vet=off (in the Batch): the verdict reads what the tests report. The tests run in this module.
	b := mutanttest.NewBatch(t, "", append(os.Environ(), childexec.ModuleGoFlags()), nil, batch)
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
