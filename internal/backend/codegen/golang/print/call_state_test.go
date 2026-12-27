package print_test

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// callStateCase is a grammar with one plain rule, inner, whose body has a function of its own. saves
// reports that the body changes a part of the state that a call saves for its caller.
type callStateCase struct {
	saves bool
	codegentest.Case
}

func callStateCases() []callStateCase {
	return []callStateCase{
		{false, codegentest.Case{Name: "nothing", Src: `rule main = (inner "!")+ $$
rule inner = "x" [0-9]* / "y" (!"z" .)+ "z"
`, Inputs: []string{"", "x12!", "x12?", "yab", "yabz!", "x!yz!", "x"}}},
		// The caller tests the variable that inner binds, whose binding ends with the call.
		{true, codegentest.Case{Name: "variables", Src: `var n int = 0
rule main = inner { n == 0 } "!" $$ / "x" "?" $$
rule inner = { n := 1 } "x" "y"? { n == 1 }
`, Inputs: []string{"", "x!", "xy!", "x?", "x"}}},
		{true, codegentest.Case{Name: "cuts", Src: `rule main = (inner "!" / "a" "c" / "b" "c")+ $$
rule inner = "a" #cut "b" / "a" "c" / "b" "d"
`, Inputs: []string{"", "ab!", "ac", "bd!", "bc", "ab!ac", "abc"}}},
	}
}

// innerCall is the printed call of the plain rule inner: the text between its comment and the end of
// its function.
var innerCall = regexp.MustCompile(`(?s)// inner, called as by invokePlain\n.*?\n}\n`)

// callStateSave is what the printed call of a plain rule saves of the state of its caller, without the
// position.
const callStateSave = "prevEnv, prevCut, frames := p.Env, p.Cut, p.FrameTop()"

// dropCallState prints every call of a plain rule without the restoring of the variables of its caller,
// as a printer that took each body to keep the state would.
func dropCallState(src []byte) []byte {
	return []byte(strings.ReplaceAll(string(src), "p.Env = prevEnv\n", "_ = prevEnv\n"))
}

// TestPlainCallState checks the printed calls of plain rules: a call saves the variables, the cut flag,
// the capture trail and the frames of its caller only where the body of the rule may change them, and
// always in the reference build, and the parsers agree with the engine. Its negative control is a
// parser that leaves the variables of a body to its caller, which must not agree.
func TestPlainCallState(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testPlainCallState)
}

func testPlainCallState(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	var cases []codegentest.Case
	for _, c := range callStateCases() {
		cases = append(cases, c.Case)
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "g", Start: "main"})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		call := innerCall.Find(code)
		if call == nil {
			t.Fatalf("%s: the parser has no printed call of inner", c.Name)
		}
		if got, want := strings.Contains(string(call), callStateSave), c.saves || callStateReference; got != want {
			t.Errorf("%s: the call of inner saves the state of its caller: %v, want %v\n%s", c.Name, got, want, call)
		}
	}
	for _, m := range codegentest.GeneratedParsersMismatches(t, goBin, cases, common.GenOptions{Recognize: true}, nil) {
		t.Error(m)
	}
	if len(codegentest.GeneratedParsersMismatches(t, goBin, cases[1:2], common.GenOptions{Recognize: true}, dropCallState)) == 0 {
		t.Error("a parser whose calls leave the variables of their bodies agrees with the engine")
	}
}
