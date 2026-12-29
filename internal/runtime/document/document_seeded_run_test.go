package document_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/middleend/corepass"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestDocumentResumesLeftRecursiveElements checks that a list whose elements use left recursion, but
// that lies on no left-recursion cycle, is recorded by the first parse and resumed after edits, with
// the results of parses from scratch: every statement but the edited one is reused.
func TestDocumentResumesLeftRecursiveElements(t *testing.T) {
	const statements = 40
	for _, src := range []string{
		"rule main = stmt* $$\nrule stmt = expr \";\"\nrule expr = expr \"+\" term / term\nrule term = [0-9]+",
		"rule main = stmt* $$\nrule stmt = a \";\"\nrule a = b \"+\" term / term\nrule b = a\nrule term = [0-9]+ / \"(\" a \")\"",
	} {
		prog := mustCompile(t, src)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			opts := ParseOptions{Backend: backend}
			d, err := prog.NewDocumentWith("main", strings.Repeat("1+2+3;", statements), opts)
			if err != nil {
				t.Fatal(err)
			}
			check := func(want int) {
				t.Helper()
				if got, fresh := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", d.Text(), opts)); got != fresh {
					t.Fatalf("%s\n%s: Document %s; fresh %s", src, backend, got, fresh)
				}
				if d.Resumed() != want {
					t.Errorf("%s\n%s: resumed %d elements, want %d", src, backend, d.Resumed(), want)
				}
			}
			check(0)
			// The operand 2 of the statement in the middle, replaced by a longer and a shorter text.
			at := statements/2*6 + 2
			for _, e := range []struct {
				end  int
				text string
			}{{at + 1, "4+5"}, {at + 3, "7"}} {
				if err := d.Edit(at, e.end, e.text); err != nil {
					t.Fatal(err)
				}
				check(statements - 1)
			}
		}
	}
}

// TestDocumentResumesRunInGrowth checks that the first Document parse of the first input of each of
// codegentest.LeftRecursionResumedRunCases resumes a run inside the growth of the rule that holds the
// repetition, with the outcome of a parse from scratch.
func TestDocumentResumesRunInGrowth(t *testing.T) {
	for _, c := range codegentest.LeftRecursionResumedRunCases() {
		prog := mustCompile(t, c.Src)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			opts := ParseOptions{Backend: backend}
			d, err := prog.NewDocumentWith("main", c.Inputs[0], opts)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", c.Inputs[0], opts)); got != want {
				t.Errorf("%s: %s: Document %s; fresh %s", c.Name, backend, got, want)
			}
			if d.Resumed() == 0 {
				t.Errorf("%s: %s: the first parse resumes no element", c.Name, backend)
			}
		}
	}
}

// TestDocumentSeededRunControl is the negative control of the static condition: one that exempts the
// repetitions whose element reaches a leader only through another rule records the runs of
// codegentest.LeftRecursionRunControlCases, and the first Document parse of each differs from a parse from
// scratch.
func TestDocumentSeededRunControl(t *testing.T) {
	corepass.SeededDirectOnly = true
	defer func() { corepass.SeededDirectOnly = false }()
	for _, c := range codegentest.LeftRecursionRunControlCases() {
		prog := mustCompile(t, c.Src)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			opts := ParseOptions{Backend: backend}
			if got, want := firstDocumentParse(t, prog, c.Inputs[0], opts), resultJSON(prog.ParseWith("main", c.Inputs[0], opts)); got == want {
				t.Errorf("%s: %s: the Document equals the fresh parse, %s", c.Name, backend, got)
			}
		}
	}
}
