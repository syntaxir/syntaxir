package document_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// seedRunCases are grammars whose recovery pass meets a run of a left-recursive repetition at a position
// first outside every growth, where each element reuses a memo entry whose evaluation read the seed of
// a growth that ended within it, and later at the start of a growth of the same leader, where the
// element reads the seed of that growth (codegentest.LeftRecursionRunCases). The rule x reaches a
// #recover that no text here needs, so that no rule of the cycle is pass-independent and the recovery
// pass evaluates the run itself, in place of taking the strict pass's results. The end of the text
// makes the strict pass of the first text fail whatever its runs gave.
var seedRunCases = func() []docCase {
	const cycle = `
rule l = r "?" / "x"+ "?" "z"
rule r = x*
rule x = &l "x" / "y" (";" #recover(skip="w"))`
	xs := strings.Repeat("x", 16) // the least number of elements that a Document records a run of
	texts := func(end, wrong string) []string {
		return []string{xs + "?z" + wrong, xs + "?z" + end, xs + "xxx?z" + wrong, xs + "?" + wrong, xs + "!" + wrong, xs + "?z" + wrong, "y;" + xs + "?" + wrong}
	}
	return []docCase{
		{"inserted end", "@start\nrule main = (&r r \"!\" / l) \";\" #missing $$" + cycle, texts(";", "")},
		{"skipped end", "@start\nrule main = (&r r \"!\" / l) (\";\" #recover(skip=\"w\")) $$" + cycle, texts(";", "w")},
	}
}()

// TestDocumentRecoveryRunOfEntriesThatReadSeed checks that the recovery pass of a Document records no
// run whose elements reuse memo entries that read a seed: every parse returns what a parse of the text
// from scratch returns. The control, whose reuse counts no such read, resumes the run in the growth
// and fails to recover the first text, which the parse from scratch recovers.
func TestDocumentRecoveryRunOfEntriesThatReadSeed(t *testing.T) {
	t.Parallel()
	for _, c := range seedRunCases {
		for _, local := range []bool{false, true} {
			for _, diff := range docDiffs(t, c, state.Tuning{}, local) {
				t.Errorf("local edits %v: %s", local, diff)
			}
		}
		prog := mustCompile(t, c.grammar)
		for _, b := range docBackends {
			for _, mut := range []int{0, state.RunForgetsEntryReads} {
				d, err := prog.NewDocumentWith("", c.texts[0], docRecovering(b, state.Tuning{RunMut: mut}))
				if err != nil {
					t.Fatal(err)
				}
				n, err := d.Parse()
				if _, recovered := err.(value.SyntaxErrors); (recovered && n.IsValid()) != (mut == 0) {
					t.Errorf("%s: %s, mutant %d: got %s; want a recovered value of the engine alone", c.name, b, mut, resultJSON(n, err))
				}
			}
		}
	}
}
