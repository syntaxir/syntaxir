package print_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedInsertionTwins checks generated parsers whose insertion program has other value-free
// twins than the program: insertion puts s in a left-recursion cycle, so that its call in the lookahead
// builds a value there, and the twin of t, which follows, takes another ID. The second grammar has a
// strict table too. Their parses equal the engine's in every entry point.
func TestGeneratedInsertionTwins(t *testing.T) {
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
