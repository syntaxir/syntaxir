package print_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// positionMarkCase is a grammar whose start rule has one choice whose first alternative changes one part
// of the state besides the position and then fails, so that the choice must restore that part before its
// second alternative: the reset of a position-only mark would leave it changed, and the result shows it (an
// action reads the capture that the failed alternative made). part names the part
// (prim.StateMark), and missing is the limit of missing tokens of the parses, 0 for none.
type positionMarkCase struct {
	part    string
	missing int
	codegentest.Case
}

// positionMarkCases holds one case for each part of a mark, and one whose alternatives change nothing
// but the position, whose marks are printed as position-only marks.
func positionMarkCases() []positionMarkCase {
	return []positionMarkCase{
		{"none", 0, codegentest.Case{Name: "position only", Src: `rule main = n:("x" "y" / "x" "z" / "w") $$ => $n
`, Inputs: []string{"", "xy", "xz", "w", "x", "xw"}}},
		{"env", 0, codegentest.Case{Name: "variables", Src: `var n int = 0
rule main = ({ n := 1 } "x" "y" / "x" { n == 0 } "z") $$
`, Inputs: []string{"", "xy", "xz", "x"}}},
		// A binding made in a called rule ends with that call and is not visible to its caller
		// (spec/language/predicates.md, Variables, Scope; spec/language/parser-expressions.md, the
		// bindings of a called rule), so the first alternative changes no part that the mark saves:
		// the choice takes a position-only mark, and the engine agrees on every input.
		{"none", 0, codegentest.Case{Name: "callee variables", Src: `var n int = 0
rule main = (inner "y" / "x" { n == 0 } "z") $$
rule inner = { n := 1 } "x"
`, Inputs: []string{"", "xy", "xz", "x"}}},
		// The variable changes only inside a lookahead, which succeeds and leaves the first alternative to fail:
		// the mark of the choice must restore it as well.
		{"env", 0, codegentest.Case{Name: "lookahead variables", Src: `var n int = 0
rule main = (&({ n := 1 } "x") "x" "y" / "x" { n == 0 } "z") $$
`, Inputs: []string{"", "xy", "xz", "x"}}},
		{"trail", 0, codegentest.Case{Name: "captures", Src: `type R = { A _ }
rule main = (a:"x" "y" / "x" "z") $$ => R{A: $a}
`, Inputs: []string{"", "xy", "xz", "x"}}},
		{"rec", 0, codegentest.Case{Name: "recovered errors", Src: `rule main = ("a" #recover(skip="b") "y" / "b" "z") $$
`, Inputs: []string{"", "ay", "by", "bz", "b"}}},
		{"missing", 3, codegentest.Case{Name: "missing tokens", Src: `rule main = ("a" ";" #missing "y" / "a" "z") $$
`, Inputs: []string{"", "a;y", "ay", "az", "a"}}},
	}
}

// positionMarkMismatches compares the Go Node parsers of the cases, whose source mutate changes when it
// is not nil, with the engine.
func positionMarkMismatches(t *testing.T, goBin string, cases []positionMarkCase, mutate func([]byte) []byte) []string {
	t.Helper()
	var got []string
	for _, c := range cases {
		if c.missing > 0 {
			got = append(got, codegentest.GeneratedParsersInsertionMismatches(t, goBin, []codegentest.Case{c.Case}, common.GenOptions{}, c.missing, mutate)...)
		} else {
			got = append(got, codegentest.GeneratedParsersMismatches(t, goBin, []codegentest.Case{c.Case}, common.GenOptions{Recognize: true}, mutate)...)
		}
	}
	return got
}

// TestGeneratedPositionMarks checks the marks of the choices of generated Go Node parsers: a mark whose
// code until the reset changes no part of the state besides the position is printed as a position-only
// mark (PosMark), and every other mark saves the whole state (Mark), and the parsers agree with the
// engine where an alternative changes each part and then fails.
func TestGeneratedPositionMarks(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedPositionMarks)
}

func testGeneratedPositionMarks(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	for _, c := range positionMarkCases() {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "g", Start: "main"})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		pos, full := strings.Count(string(code), "p.PosMark()"), strings.Count(string(code), "p.Mark()")
		if c.part == "none" && !positionMarksReference && (pos == 0 || full != 0) {
			t.Errorf("%s: %d position-only marks and %d whole marks, want only position-only marks", c.Name, pos, full)
		}
		if c.part == "none" && positionMarksReference && (pos != 0 || full == 0) {
			t.Errorf("%s: %d position-only marks and %d whole marks, want only whole marks in the reference build", c.Name, pos, full)
		}
		if c.part != "none" && full == 0 {
			t.Errorf("%s: no mark saves the state that an alternative changes (%s)", c.Name, c.part)
		}
	}
	for _, m := range positionMarkMismatches(t, goBin, positionMarkCases(), nil) {
		t.Error(m)
	}
}
