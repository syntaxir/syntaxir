package print_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/middleend/flowpass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// literalMissCases are grammars whose literals the generated Go parsers compare in place, and miss:
// literals of one to four code points, with and without U+FFFD, which an invalid byte of the input
// decodes to and so matches, on inputs with invalid bytes, in a choice, after trivia and in an
// Operators Rule.
func literalMissCases() []codegentest.Case {
	return []codegentest.Case{
		{Name: "replacement literals", Src: "rule main = (\"a�\" / \"�\" / \"b\" / \"�c\")* $$\n",
			Inputs: []string{"", "a\xff", "\xff", "a�", "�", "b", "\xffc", "a\xffb\xff\xffc", "ab", "c", "a", "\xfe\xff", "\xef\xbf"}},
		{Name: "missed literals", Src: "rule main = ws (\"let\" ws id ws \"=\" ws id ws \";\" ws / \"if\" ws id ws \"{\" ws main? ws \"}\" ws)* $$\nrule id = [a-z]+\nrule ws = [ ]*\n",
			Inputs: []string{"let a = b;", "if a { let b = c; }", "let a b;", "lex", "if a {", "le", "let a = b", "if a {}x", "é", "let\xff"}},
		{Name: "missed operators", Src: "rule main = e $$\nrule e = #operators {\n    operand [0-9]+\n    operand \"(\" e \")\"\n    level { infix left \"+\" / \"-\" }\n    level { infix left \"**\" / \"*\" }\n    level { prefix \"-\" }\n}\n",
			Inputs: []string{"1+2*3", "1**2", "(1+2", "1+", "-1*-2", "1*", "1+\xff", "((1))"}},
	}
}

// TestLiteralMisses compares the generated Go parsers with the engine on literalMissCases, with the
// misses of literals compared in place recorded directly (literal-misses) and through the library's
// match: values, errors, expectations and exact compute units in Node and typed parsers, Documents
// and reader parses. A library in which a tracked parse records the misses directly must differ in
// Documents, which compare no literal in place and record what each read examines.
func TestLiteralMisses(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := literalMissCases()
	for _, o := range []common.GenOptions{{}, {NoOpt: []string{flowpass.PassLiteralMisses}}} {
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, o, nil) {
			t.Errorf("%v: %s", o.NoOpt, m)
		}
		doc := o
		doc.Document = true
		for _, m := range codegentest.GeneratedParsersMismatches(t, goBin, cases, doc, nil) {
			t.Errorf("%v, Document: %s", o.NoOpt, m)
		}
	}
	for _, m := range codegentest.GeneratedReaderMismatches(t, goBin, cases) {
		t.Error(m)
	}
	const set = "p.UntrackedInPlace = p.Src != \"\" && !p.track"
	lib := codegentest.LibCopyWith(t, func(name, src string) string {
		if name != "lib.go" {
			return src
		}
		if strings.Count(src, set) != 2 {
			t.Fatalf("libgo/lib.go sets UntrackedInPlace %d times as %q, want 2", strings.Count(src, set), set)
		}
		return strings.ReplaceAll(src, set, "p.UntrackedInPlace = p.Src != \"\"")
	}, nil)
	if len(codegentest.GeneratedParsersMismatchesWithLib(t, goBin, lib, cases, common.GenOptions{Document: true}, nil)) == 0 {
		t.Error("parsers whose Documents record the misses of literals directly agree with the engine")
	}
}

// TestLiteralSkips compares the generated Go parsers with the engine on literalMissCases, with every
// literal matched by the library without its value (literal-skips): values, errors, expectations and
// exact compute units in Node and typed parsers, Documents and reader parses.
func TestLiteralSkips(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := literalMissCases()
	o := common.GenOptions{Opt: map[string]int{flowpass.PassInlineLiterals: 0, flowpass.PassLiteralSkips: 1}}
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, o, nil) {
		t.Error(m)
	}
	o.Document = true
	for _, m := range codegentest.GeneratedParsersMismatches(t, goBin, cases, o, nil) {
		t.Errorf("Document: %s", m)
	}
}
