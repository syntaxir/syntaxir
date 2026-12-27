package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/middleend/flowpass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// guardReadsGrammar has choices whose guards read the character that their alternatives begin with: classes
// with characters outside ASCII and outside the Basic Multilingual Plane, a class that the replacement
// character is in, literals of one to five characters, one that begins like another, one with the
// replacement character and a case-insensitive one, and a guard that skips a call of a rule.
const guardReadsGrammar = `@start
rule main = (item / -" ")* $$
rule item = [a-c\u{e9}\u{1d11e}] [0-9]? / x:[\uFFFD-\uFFFF] "!" / group / "<" name ">" / "</" name ">" / "<!--" / "wxyzv" / "wxyz" / "\uFFFDq" / "end"i
rule group = "(" item* ")"
rule name = [m-p] [m-p0-9]*
`

// guardReadsInputs end the input before, inside and after each literal and class, and miss each of them.
var guardReadsInputs = []string{
	"", " ", "a", "a1b", "\u00e9\U0001d11e2", "\U0001d11e\U0001d11e", "\ufffd!", "\ufffd", "\ufffdq", "\ufffd?",
	"(", "(a", "(a1(b))", "()", ")", "<", "<m", "<m0>", "</", "</n>", "</n", "<!", "<!-", "<!--", "<!--a",
	"w", "wxy", "wxyz", "wxyzv", "wxyza", "END end En", "en", "enD", "a <m></m> (wxyz \u00e9)", "?",
}

// guardReadsOff turns the reads in place of the guards and of what follows them off.
var guardReadsOff = []string{common.DirectReads, flowpass.PassGuardedClasses, flowpass.PassInlineLiterals}

// guardReadsMarks are the texts that each setting prints in the parser of guardReadsGrammar: the guard of the
// literal "(", the comparison of the literal ">" and the size of the character that a guard kept.
var guardReadsMarks = map[string]string{
	common.DirectReads:          "(p.pos < p.inPlace.length ? p.inPlace[p.pos] !== 40 : p.matchChar(40, false) < 0)",
	flowpass.PassInlineLiterals: "if (p.pos < p.inPlace.length && p.inPlace[p.pos] === 62) {",
	flowpass.PassGuardedClasses: "p.pos += x",
}

// TestGuardReadsTSPrinted checks that each setting prints its form, and that its form does not stay with the
// setting off; a parser with Documents keeps the second read of a class.
func TestGuardReadsTSPrinted(t *testing.T) {
	t.Parallel()
	g, err := parseTest(guardReadsGrammar)
	if err != nil {
		t.Fatal(err)
	}
	has := func(opts common.GenOptions, mark string) bool {
		opts.Start = "main"
		code, err := codegentest.GenerateTSBundle(g, opts)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(string(code), mark)
	}
	for name, mark := range guardReadsMarks {
		if !has(common.GenOptions{}, mark) {
			t.Errorf("%s: the parser has no %q", name, mark)
		}
		if has(common.GenOptions{NoOpt: []string{name}}, mark) {
			t.Errorf("%s off: the parser has %q", name, mark)
		}
	}
	if has(common.GenOptions{Document: true}, guardReadsMarks[flowpass.PassGuardedClasses]) {
		t.Error("a class of a parser with Documents consumes the guard's character")
	}
}

// guardReadsMutants break the forms, each in one way that a tree, an expectation or a count of units shows.
var guardReadsMutants = []struct{ name, old, new string }{
	{"a guard skips an alternative that matches", "p.inPlace[p.pos] !== 40", "p.inPlace[p.pos] === 40"},
	{"a literal passes the end of its text", "p.pos += 1;\n", "p.pos += 2;\n"},
	{"a literal counts no units", "p.units += 1;\n", ""},
	{"a literal compares its first character only", " && p.inPlace[p.pos + 1] === 47", ""},
}

// TestGuardReadsTSLimits checks that a parser whose guards, guarded classes and short literals read in place
// gives, under every compute limit, the tree, the error, the units and the polls of one that reads each of
// them with the library, in both units, and that a parser with a broken form does not.
func TestGuardReadsTSLimits(t *testing.T) {
	t.Parallel()
	run := func(t *testing.T, opts common.GenOptions, mutate func(string) string) string {
		return directReadsRun(t, guardReadsGrammar, guardReadsInputs, opts, mutate)
	}
	want := run(t, common.GenOptions{NoOpt: guardReadsOff}, nil)
	for i := range guardReadsOff {
		noOpt := append(append([]string(nil), guardReadsOff[:i]...), guardReadsOff[i+1:]...)
		if got := run(t, common.GenOptions{NoOpt: noOpt}, nil); got != want {
			at := codegentest.DiffAt(got, want)
			t.Errorf("the parser with %s only differs:\n got  %s\n want %s", guardReadsOff[i], codegentest.Clip(got, at), codegentest.Clip(want, at))
		}
	}
	if got := run(t, common.GenOptions{}, nil); got != want {
		at := codegentest.DiffAt(got, want)
		t.Fatalf("the parser that reads in place differs:\n got  %s\n want %s", codegentest.Clip(got, at), codegentest.Clip(want, at))
	}
	for _, m := range guardReadsMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			got := run(t, common.GenOptions{}, func(src string) string {
				if !strings.Contains(src, m.old) {
					t.Errorf("the parser has no text %q to change", m.old)
				}
				return strings.ReplaceAll(src, m.old, m.new)
			})
			if got == want {
				t.Error("the changed parser gives the same output")
			}
		})
	}
}

// TestGuardReadsTSMatchEngine checks the parsers with each setting off and with all on against the engine, in
// both units with their counts, and with a Document before and after edits.
func TestGuardReadsTSMatchEngine(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	node := tooltest.RequireNode(t)
	cases := []codegentest.Case{{Name: "guard reads", Src: guardReadsGrammar, Inputs: guardReadsInputs}}
	for _, noOpt := range [][]string{nil, guardReadsOff, guardReadsOff[:1], guardReadsOff[1:2], guardReadsOff[2:]} {
		for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, common.GenOptions{NoOpt: noOpt}, nil) {
			t.Errorf("without %q: %s", noOpt, m)
		}
		codegentest.TSParsersCorpus(t, node, cases, common.GenOptions{NoOpt: noOpt, Document: true})
	}
}
