package document_test

import (
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestDocumentRunOfEntriesThatReadSeed checks the first Document parse of the grammars of
// codegentest.LeftRecursionRunCases and LeftRecursionRunControlCases against a parse from scratch: a run whose elements reuse memo
// entries that read the seed of a growth is not recorded, though the growth ended within the
// evaluation of the entry.
func TestDocumentRunOfEntriesThatReadSeed(t *testing.T) {
	for _, c := range append(codegentest.LeftRecursionRunCases(), codegentest.LeftRecursionRunControlCases()...) {
		prog := mustCompile(t, c.Src)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			opts := ParseOptions{Backend: backend}
			for _, in := range c.Inputs {
				if got, want := firstDocumentParse(t, prog, in, opts), resultJSON(prog.ParseWith("main", in, opts)); got != want {
					t.Errorf("%s: %s %q: Document %s; fresh %s", c.Name, backend, in, got, want)
				}
			}
		}
	}
}

// firstDocumentParse returns the outcome of the first parse of a Document of text.
func firstDocumentParse(t *testing.T, prog *Program, text string, opts ParseOptions) string {
	t.Helper()
	d, err := prog.NewDocumentWith("main", text, opts)
	if err != nil {
		t.Fatal(err)
	}
	return resultJSON(d.Parse())
}

// TestDocumentRunOfEntriesThatReadSeedControl is the negative control: a reuse that does not count the
// seeds that the evaluation of the entry read makes the first parse of the first input of each of
// codegentest.LeftRecursionRunControlCases differ.
func TestDocumentRunOfEntriesThatReadSeedControl(t *testing.T) {
	for _, c := range codegentest.LeftRecursionRunControlCases() {
		prog := mustCompile(t, c.Src)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			opts := ParseOptions{Backend: backend, Tune: state.Tuning{RunMut: state.RunForgetsEntryReads}}
			if got, want := firstDocumentParse(t, prog, c.Inputs[0], opts), resultJSON(prog.ParseWith("main", c.Inputs[0], opts)); got == want {
				t.Errorf("%s: %s: the Document equals the fresh parse, %s", c.Name, backend, got)
			}
		}
	}
}
