package print_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedInsertionTwins checks generated parsers whose insertion program has other value-free twins
// than the program: insertion puts s in a left-recursion cycle, so that its call in the lookahead builds a
// value there, and the twin of t, which follows, takes another ID. A predicate that reads the value of s
// makes the recognizer build it, and gives the recognizer a twin of s that insertion takes away. Their node
// and typed parses and their recognitions, with the limits of missing tokens that insert nothing and some,
// and their stream parses equal the engine's, and the parses of their Documents equal those from scratch.
func TestGeneratedInsertionTwins(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	cases := []codegentest.Case{{Name: "insertion", Src: `rule main = &s &t s $$
rule s = "(" #missing s "x" / "a"
rule t = "a" / "b" / "("`, Inputs: []string{"a", "(ax", "ax", "(a", "(axb", "b"}},
		{Name: "insertion with a predicate", Src: `rule main = &s &t k:s &{$k.End >= 1} $$
rule s = "(" #missing s "x" / "a"
rule t = "a" / "b" / "("`, Inputs: []string{"a", "(ax", "ax", "(a", "(axb", "b"}}}
	for _, limit := range []int{0, 8} {
		for _, m := range codegentest.GeneratedParsersInsertionMismatches(t, goBin, cases, common.GenOptions{Types: true}, limit, nil) {
			t.Errorf("limit %d: %s", limit, m)
		}
		for _, m := range codegentest.GeneratedTypesInsertionMismatches(t, goBin, cases, codegentest.ConvertRoute(), limit, len(cases)) {
			t.Errorf("typed, limit %d: %s", limit, m)
		}
	}
	for _, m := range generatedStreamInsertionMismatches(t, goBin, codegentest.LibCopy(), cases) {
		t.Error("stream: " + m)
	}
	for _, typed := range []bool{false, true} {
		for _, m := range generatedDocumentInsertionMismatches(t, goBin, codegentest.LibCopy(), cases, false, typed) {
			t.Errorf("Document, typed %v: %s", typed, m)
		}
	}
}

// TestGeneratedInsertionTwinPasses checks the entry points of the passes on the grammars of
// TestGeneratedInsertionTwins: the second grammar has a strict table too. Their parses equal the
// engine's in every entry point.
func TestGeneratedInsertionTwinPasses(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	const rules = "\nrule s = \"(\" #missing s \"x\" / \"a\"\nrule t = \"a\" / \"b\" / \"(\""
	inputs := []string{"a", "(ax", "ax", "(a", "(axb", "b"}
	cases := []passCase{
		{"insertion", "rule main = &s &t s $$" + rules, "main", inputs, passModes},
		{"insertion and strict", "rule main = &s &t (s \";\") #recover(skip=[^;]* \";\") $$" + rules, "main", append([]string{"a;", "(ax;", "axx;"}, inputs...), passModes},
	}
	for _, m := range generatedPassMismatches(t, goBin, codegentest.LibCopy(), cases) {
		t.Error(m)
	}
}
